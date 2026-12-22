package service

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (f *farmEnv) assist(staff, farmer *models.User, name string, e, n float64) (*TeamFarm, error) {
	return f.svc.AssistCreate(f.ctx, staff.ID.Hex(), models.FarmAssistRequest{FarmerID: farmer.ID.Hex(), FarmRequest: models.FarmRequest{Name: name, Ring: ringAt(e, n, 100)}})
}

func (f *farmEnv) mustAssist(staff, farmer *models.User, name string, e, n float64) *TeamFarm {
	f.t.Helper()
	got, err := f.assist(staff, farmer, name, e, n)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func TestAssistCreatesADraftOwnedByTheFarmer(t *testing.T) {
	f := newFarmEnv(t)
	got := f.mustAssist(f.staffA, f.farmer, "Helped Field", 0, 0)
	if got.Status != models.FarmDraft || got.FarmerID != f.farmer.ID.Hex() || len(got.Ring) != 4 {
		t.Fatalf("%+v", got)
	}
	own, err := f.svc.List(f.ctx, f.farmer.ID.Hex())
	if err != nil || len(own) != 1 || own[0].AssistedBy != f.staffA.ID || own[0].AssistedAt == nil || own[0].TenantID != f.tenantA.ID {
		t.Fatalf("farmer's list: %+v %v", own, err)
	}
	b, _ := json.Marshal(own[0])
	if !strings.Contains(string(b), `"assisted":true`) || strings.Contains(string(b), f.staffA.ID.Hex()) || strings.Contains(string(b), "assistedBy") {
		t.Errorf("owner JSON: %s", b)
	}
	plain := f.create(f.farmer, "Own", ringAt(500, 0, 100))
	if b, _ := json.Marshal(plain); !strings.Contains(string(b), `"assisted":false`) {
		t.Errorf("own farm: %s", b)
	}
}

func TestAssistRefusesWhoMayNotAssist(t *testing.T) {
	f := newFarmEnv(t)
	noPerm := f.staffWith("noperm@x.com", []string{models.PermProgramsManage})
	for name, u := range map[string]*models.User{"staff without the permission": noPerm, "the Platform Admin": f.super, "a farmer": f.farmer} {
		if _, err := f.assist(u, f.other, "x", 0, 0); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s create: %v", name, err)
		}
		if _, err := f.svc.AssistList(f.ctx, u.ID.Hex()); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s list: %v", name, err)
		}
		if _, err := f.assistUpdate(u.ID.Hex(), bson.NewObjectID().Hex(), models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s update: %v", name, err)
		}
		if err := f.svc.AssistDelete(f.ctx, u.ID.Hex(), bson.NewObjectID().Hex()); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s delete: %v", name, err)
		}
	}
	if n, _ := f.repo.CountByFarmer(f.ctx, f.other.ID); n != 0 {
		t.Error("a refused person created a farm")
	}
}

func TestAssistOnlyForAnApprovedFarmerOfTheSameMunicipality(t *testing.T) {
	f := newFarmEnv(t)
	pending := f.pendingFarmer("pend@x.com")
	rejected := f.mk("rej@x.com", "Rey", models.RoleFarmer, models.StatusRejected, region, province, "Malaybalay")
	rejected = f.place(rejected, f.tenantA, nil)
	if _, err := f.db.Collection("users").UpdateOne(f.ctx, bson.M{"_id": rejected.ID}, bson.M{"$set": bson.M{"status": models.StatusRejected}}); err != nil {
		t.Fatal(err)
	}
	buyer := f.approve(f.place(f.mk("buy@x.com", "Bo", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"), f.tenantA, nil))
	for name, id := range map[string]string{"another municipality's farmer": f.farmB.ID.Hex(), "pending": pending.ID.Hex(), "rejected": rejected.ID.Hex(),
		"buyer": buyer.ID.Hex(), "unknown": bson.NewObjectID().Hex(), "not an id": "nope", "the verifier": f.staffA.ID.Hex()} {
		_, err := f.svc.AssistCreate(f.ctx, f.staffA.ID.Hex(), models.FarmAssistRequest{FarmerID: id, FarmRequest: models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}})
		if !errors.Is(err, ErrFarmNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n, _ := f.repo.CountByFarmer(f.ctx, f.farmB.ID); n != 0 {
		t.Error("a farm was made for another municipality's farmer")
	}
	// the answer does not depend on the body: an invalid outline for a stranger is still "not found"
	if _, err := f.svc.AssistCreate(f.ctx, f.staffA.ID.Hex(), models.FarmAssistRequest{FarmerID: f.farmB.ID.Hex()}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("probe: %v", err)
	}
}

func TestAssistKeepsTheFarmersCap(t *testing.T) {
	f := newFarmEnv(t)
	for i := 0; i < models.MaxFarmsPerFarmer; i++ {
		f.mustAssist(f.staffA, f.farmer, fmt.Sprintf("F%d", i), float64(i)*300, 0)
	}
	if _, err := f.assist(f.staffA, f.farmer, "one too many", 9000, 0); !errors.Is(err, ErrFarmTooMany) {
		t.Errorf("cap: %v", err)
	}
	if _, err := f.svc.Create(f.ctx, f.farmer.ID.Hex(), models.FarmRequest{Name: "own", Ring: ringAt(9000, 0, 100)}); !errors.Is(err, ErrFarmTooMany) {
		t.Errorf("the farmer's own count includes assisted farms: %v", err)
	}
}

func TestStaffCanNeverSendAnAssistedFarm(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	// Submit works on the caller's own farms only: the verifier owns none, so the id is "not found" and the farm stays a draft
	if _, err := f.svc.Submit(f.ctx, f.staffA.ID.Hex(), farm.ID, models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("staff submit: %v", err)
	}
	// the team verbs refuse a draft
	if _, err := f.svc.Verify(f.ctx, f.staffA.ID.Hex(), farm.ID, 1, ""); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("verify a draft: %v", err)
	}
	if got, _ := f.svc.Get(f.ctx, f.farmer.ID.Hex(), farm.ID); got.Status != models.FarmDraft || got.ConsentAt != nil {
		t.Errorf("the farm moved: %+v", got)
	}
	// the farmer sends it with their own consent
	oid, _ := bson.ObjectIDFromHex(farm.ID)
	sent := f.submit(f.farmer, &models.Farm{ID: oid})
	if sent.Status != models.FarmSubmitted || sent.ConsentAt == nil {
		t.Errorf("%+v", sent)
	}
	// once sent, the verifier can no longer change or delete it through the assisted routes
	if _, err := f.assistUpdate(f.staffA.ID.Hex(), farm.ID, models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("update after send: %v", err)
	}
	if err := f.svc.AssistDelete(f.ctx, f.staffA.ID.Hex(), farm.ID); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("delete after send: %v", err)
	}
	if l, _ := f.svc.AssistList(f.ctx, f.staffA.ID.Hex()); len(l) != 0 {
		t.Errorf("a sent farm is still in the assisted list: %v", l)
	}
	// a sent farm that went back to draft (verified, then redrawn by the farmer) is the farmer's alone: no staff edit
	if _, err := f.db.Collection("farms").UpdateOne(f.ctx, bson.M{"_id": oid}, bson.M{"$set": bson.M{"status": models.FarmDraft}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AssistDelete(f.ctx, f.staffA.ID.Hex(), farm.ID); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("delete of a once-sent draft: %v", err)
	}
}

func TestAssistedEditAndDeleteOnlyByTheMakerWhileDraft(t *testing.T) {
	f := newFarmEnv(t)
	colleague := f.staffWith("col@x.com", []string{models.PermFarmsVerify})
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	req := models.FarmRequest{Name: "Renamed", Ring: ringAt(0, 0, 150), Crops: []string{"Rice"}}
	// a colleague, another municipality's verifier and the farmer's own farms are all "not found"
	own := f.create(f.farmer, "Own", ringAt(600, 0, 100))
	for name, c := range map[string]struct{ who, id string }{
		"colleague": {colleague.ID.Hex(), farm.ID}, "other municipality": {f.staffB.ID.Hex(), farm.ID}, "farmer's own farm": {f.staffA.ID.Hex(), own.ID.Hex()}, "bad id": {f.staffA.ID.Hex(), "nope"},
	} {
		if _, err := f.assistUpdate(c.who, c.id, req); !errors.Is(err, ErrFarmNotFound) {
			t.Errorf("%s update: %v", name, err)
		}
		if err := f.svc.AssistDelete(f.ctx, c.who, c.id); !errors.Is(err, ErrFarmNotFound) {
			t.Errorf("%s delete: %v", name, err)
		}
	}
	got, err := f.assistUpdate(f.staffA.ID.Hex(), farm.ID, req)
	if err != nil || got.Name != "Renamed" || got.Version != 2 || got.Status != models.FarmDraft || got.AreaHa < 2 {
		t.Fatalf("update: %+v %v", got, err)
	}
	if l, _ := f.svc.AssistList(f.ctx, f.staffA.ID.Hex()); len(l) != 1 {
		t.Errorf("list: %v", l)
	}
	if l, _ := f.svc.AssistList(f.ctx, colleague.ID.Hex()); len(l) != 0 {
		t.Errorf("a colleague sees %v", l)
	}
	if err := f.svc.AssistDelete(f.ctx, f.staffA.ID.Hex(), farm.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.List(f.ctx, f.farmer.ID.Hex()); len(l) != 1 || l[0].ID != own.ID {
		t.Errorf("farmer's farms after delete: %v", l)
	}
}

func TestAssistAuditAndNotificationCarryNoOutline(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	if _, err := f.assistUpdate(f.staffA.ID.Hex(), farm.ID, models.FarmRequest{Name: "Helped 2", Ring: ringAt(10, 10, 100)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AssistDelete(f.ctx, f.staffA.ID.Hex(), farm.ID); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{models.AuditFarmAssistCreate, models.AuditFarmAssistUpdate, models.AuditFarmAssistDelete} {
		if f.count(a, models.AuditOutcomeSuccess) != 1 {
			t.Errorf("%s not audited once", a)
		}
	}
	var docs []bson.M
	for _, coll := range []string{"audit_logs", "notifications"} {
		cur, err := f.db.Collection(coll).Find(f.ctx, bson.M{})
		if err != nil {
			t.Fatal(err)
		}
		var d []bson.M
		if err := cur.All(f.ctx, &d); err != nil {
			t.Fatal(err)
		}
		docs = append(docs, d...)
	}
	raw, _ := json.Marshal(docs)
	for _, bad := range []string{"125.13", "8.151", "125.1", `"ring"`} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("an outline value %q reached the audit trail or a notification: %s", bad, raw)
		}
	}
	var n []bson.M
	cur, _ := f.db.Collection("notifications").Find(f.ctx, bson.M{"user_id": f.farmer.ID})
	_ = cur.All(f.ctx, &n)
	if len(n) != 1 || n[0]["link"] != "/farms" || !strings.Contains(fmt.Sprint(n[0]["message"]), "marked a farm with you") {
		t.Errorf("the farmer's notification: %v", n)
	}
}

func TestDraftsStayOutOfTheTeamListCountsAndFunnel(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	s := f.staffA.ID.Hex()
	if l, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{}); len(l) != 0 {
		t.Errorf("list: %v", l)
	}
	if n, _ := f.svc.PendingCount(f.ctx, s); n != 0 {
		t.Errorf("pending: %d", n)
	}
	if _, err := f.svc.TeamGet(f.ctx, s, farm.ID); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("get: %v", err)
	}
	st, err := f.svc.TeamStats(f.ctx, s)
	if err != nil || st.Funnel.Submitted+st.Funnel.Verified+st.Funnel.SentBack != 0 || st.Farms != 0 {
		t.Errorf("stats: %+v %v", st, err)
	}
	if data, _, _, err := f.svc.ExportFarms(f.ctx, s, "geojson", ""); err != nil || strings.Contains(string(data), "Helped") {
		t.Errorf("export: %v", err)
	}
}

func TestMyExportMarksAssistedFarmsWithoutNamingStaff(t *testing.T) {
	f := newFarmEnv(t)
	f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	f.create(f.farmer, "Own", ringAt(500, 0, 100))
	rows := f.exportFarms(f.farmer)
	if len(rows) != 3 || rows[0][len(rows[0])-1] != "assisted" {
		t.Fatalf("rows: %v", rows)
	}
	yes := 0
	for _, r := range rows[1:] {
		if r[len(r)-1] == "yes" {
			yes++
		}
		if strings.Contains(strings.Join(r, ","), f.staffA.ID.Hex()) {
			t.Errorf("the staff id is in the export: %v", r)
		}
	}
	if yes != 1 {
		t.Errorf("assisted rows: %d", yes)
	}
}

func TestFarmTargetSettingAndStats(t *testing.T) {
	f := newFarmEnv(t)
	admin := f.adminOf(f.tenantA, "tgt@x.com")
	st, _ := f.svc.TeamStats(f.ctx, f.staffA.ID.Hex())
	if st.TargetDays != 5 {
		t.Errorf("default %d", st.TargetDays)
	}
	for name, u := range map[string]*models.User{"staff": f.staffA, "farmer": f.farmer, "the Platform Admin": f.super} {
		if err := f.svc.SetFarmTarget(f.ctx, u.ID.Hex(), 3); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []int{0, -1, 31} {
		if err := f.svc.SetFarmTarget(f.ctx, admin.ID.Hex(), bad); !isFarmInvalid(err, "between 1 and 30") {
			t.Errorf("%d: %v", bad, err)
		}
	}
	for _, ok := range []int{1, 30, 3} {
		if err := f.svc.SetFarmTarget(f.ctx, admin.ID.Hex(), ok); err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := f.svc.TeamStats(f.ctx, f.staffA.ID.Hex()); st.TargetDays != 3 {
		t.Errorf("stats target %d", st.TargetDays)
	}
	if st, _ := f.svc.TeamStats(f.ctx, f.staffB.ID.Hex()); st.TargetDays != 5 {
		t.Errorf("another municipality's target moved: %d", st.TargetDays)
	}
	if f.count(models.AuditTenantSettings, models.AuditOutcomeSuccess) != 3 {
		t.Error("each change is audited")
	}
}

func TestReminderUsesTheMunicipalitysTarget(t *testing.T) {
	f := newFarmEnv(t)
	e := f.auditEnv
	job := ApproverReminderJob(e.tenants, e.users, f.repo, nil, nil)
	now := time.Now()
	farm := f.submit(f.farmer, f.create(f.farmer, "Waiting", ringAt(0, 0, 100)))
	if _, err := e.db.Collection("farms").UpdateOne(e.ctx, bson.M{"_id": farm.ID}, bson.M{"$set": bson.M{"submitted_at": now.AddDate(0, 0, -4)}}); err != nil {
		t.Fatal(err)
	}
	if got, err := job.Run(e.ctx, now); err != nil || got["farms"] != 0 {
		t.Fatalf("4 days against the default 5: %v %v", got, err)
	}
	e.setTenant(e.tenantA, bson.M{"farm_target_days": 3})
	if got, err := job.Run(e.ctx, now); err != nil || got["farms"] != 1 {
		t.Fatalf("4 days against a target of 3: %v %v", got, err)
	}
	if again, _ := job.Run(e.ctx, now.Add(time.Hour)); again["farms"] != 0 {
		t.Errorf("still at most once per 3 days: %v", again)
	}
}

// exportFarms is the farmer's my-farms.csv from the personal data export.
func (f *farmEnv) exportFarms(u *models.User) [][]string {
	f.t.Helper()
	exp := NewExportService(f.tsvc, repository.NewExportRepository(f.db), repository.NewInvoiceRepository(f.db), f.audit)
	x, err := exp.PrepareMyExport(f.ctx, u.ID.Hex())
	if err != nil {
		f.t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := x.Write(f.ctx, &buf); err != nil {
		f.t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, zf := range zr.File {
		if zf.Name != "my-farms.csv" {
			continue
		}
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")))).ReadAll()
		if err != nil {
			f.t.Fatal(err)
		}
		return rows
	}
	f.t.Fatal("no my-farms.csv")
	return nil
}

func TestAssistFarmerSearchShowsOnlyIdNameBarangay(t *testing.T) {
	f := newFarmEnv(t)
	s := f.staffA.ID.Hex()
	pending := f.pendingFarmer("pendsearch@x.com")
	got, err := f.svc.AssistFarmers(f.ctx, s, f.farmer.FirstName)
	if err != nil || len(got) == 0 {
		t.Fatalf("%v %v", got, err)
	}
	raw, _ := json.Marshal(got)
	var rows []map[string]any
	_ = json.Unmarshal(raw, &rows)
	for _, r := range rows {
		if len(r) != 3 || r["id"] == nil || r["name"] == nil || r["barangay"] == nil {
			t.Errorf("fields: %v", r)
		}
	}
	for _, bad := range []string{f.farmer.Email, f.farmB.ID.Hex(), pending.ID.Hex(), f.farmB.FirstName} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("%q in %s", bad, raw)
		}
	}
	if got, _ := f.svc.AssistFarmers(f.ctx, s, f.farmB.FirstName); len(got) != 0 {
		t.Errorf("another municipality's farmer: %v", got)
	}
	if got, _ := f.svc.AssistFarmers(f.ctx, s, ".*"); len(got) != 0 {
		t.Errorf("a pattern matched: %v", got)
	}
	if got, _ := f.svc.AssistFarmers(f.ctx, s, f.farmer.FirstName[:2]); len(got) != 0 {
		t.Errorf("two letters: %v", got)
	}
	for _, u := range []*models.User{f.super, f.farmer, f.staffWith("np2@x.com", []string{models.PermProgramsManage})} {
		if _, err := f.svc.AssistFarmers(f.ctx, u.ID.Hex(), "an"); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v", u.Role, err)
		}
	}
}

func TestWaitingQueueIsOldestFirstAndPages(t *testing.T) {
	f := newFarmEnv(t)
	now := time.Now()
	var ids []string
	for i := 0; i < 3; i++ {
		farm := f.sent(f.farmer, fmt.Sprintf("Q%d", i), float64(i)*300, 0)
		f.stamp(farm, models.FarmSubmitted, now.Add(time.Duration(-i)*time.Hour), now) // Q2 waited longest
		ids = append(ids, farm.ID.Hex())
	}
	got, err := f.svc.TeamList(f.ctx, f.staffA.ID.Hex(), FarmListQuery{Status: "submitted", Limit: 2})
	if err != nil || len(got) != 2 || got[0].ID != ids[2] || got[1].ID != ids[1] {
		t.Fatalf("first page: %v %v", got, err)
	}
	next, _ := f.svc.TeamList(f.ctx, f.staffA.ID.Hex(), FarmListQuery{Status: "submitted", Limit: 2, Before: got[1].ID})
	if len(next) != 1 || next[0].ID != ids[0] {
		t.Errorf("second page: %v", next)
	}
}

func TestAssistEditOfASentFarmIsNotFound(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	oid, _ := bson.ObjectIDFromHex(farm.ID)
	// a non-draft status without any consent time must still be refused
	if _, err := f.db.Collection("farms").UpdateOne(f.ctx, bson.M{"_id": oid}, bson.M{"$set": bson.M{"status": models.FarmRejected}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.assistUpdate(f.staffA.ID.Hex(), farm.ID, models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := f.svc.AssistDelete(f.ctx, f.staffA.ID.Hex(), farm.ID); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("delete: %v", err)
	}
}

// assistUpdate sends the farm's stored version, like a screen that just read it.
func (f *farmEnv) assistUpdate(who, id string, req models.FarmRequest) (*TeamFarm, error) {
	v := 0
	if oid, err := bson.ObjectIDFromHex(id); err == nil {
		var d struct {
			Version int `bson:"version"`
		}
		_ = f.db.Collection("farms").FindOne(f.ctx, bson.M{"_id": oid}).Decode(&d)
		v = d.Version
	}
	return f.svc.AssistUpdate(f.ctx, who, id, models.FarmAssistUpdateRequest{Version: v, FarmRequest: req})
}

func TestTheFarmersEditEndsTheVerifiersAccess(t *testing.T) {
	f := newFarmEnv(t)
	s := f.staffA.ID.Hex()
	farm := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	if _, err := f.svc.Update(f.ctx, f.farmer.ID.Hex(), farm.ID, models.FarmRequest{Name: "Mine now", Ring: ringAt(0, 0, 100)}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.svc.AssistList(f.ctx, s); len(l) != 0 {
		t.Errorf("list after the farmer's edit: %v", l)
	}
	if _, err := f.assistUpdate(s, farm.ID, models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := f.svc.AssistDelete(f.ctx, s, farm.ID); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("delete: %v", err)
	}
	got, _ := f.svc.Get(f.ctx, f.farmer.ID.Hex(), farm.ID)
	if b, _ := json.Marshal(got); !strings.Contains(string(b), `"assisted":true`) {
		t.Errorf("the note must survive the edit: %s", b)
	}
	if rows := f.exportFarms(f.farmer); rows[1][len(rows[1])-1] != "yes" {
		t.Errorf("export: %v", rows)
	}
}

func TestAssistUpdateJudgesOwnershipBeforeTheBody(t *testing.T) {
	f := newFarmEnv(t)
	mine := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	bad := models.FarmRequest{Name: "", Ring: nil}
	for name, c := range map[string]struct{ who, id string }{
		"unknown": {f.staffA.ID.Hex(), bson.NewObjectID().Hex()}, "colleague's": {f.staffWith("c2@x.com", []string{models.PermFarmsVerify}).ID.Hex(), mine.ID},
		"other municipality": {f.staffB.ID.Hex(), mine.ID},
	} {
		if _, err := f.assistUpdate(c.who, c.id, bad); !errors.Is(err, ErrFarmNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.assistUpdate(f.staffA.ID.Hex(), mine.ID, bad); !isFarmInvalid(err, "name") {
		t.Errorf("own farm, bad body: %v", err)
	}
}

func TestAssistUpdateNeedsTheCurrentVersion(t *testing.T) {
	f := newFarmEnv(t)
	mine := f.mustAssist(f.staffA, f.farmer, "Helped", 0, 0)
	req := models.FarmRequest{Name: "Changed", Ring: ringAt(0, 0, 100)}
	for _, v := range []int{0, 2, 99} {
		if _, err := f.svc.AssistUpdate(f.ctx, f.staffA.ID.Hex(), mine.ID, models.FarmAssistUpdateRequest{Version: v, FarmRequest: req}); !errors.Is(err, ErrFarmChanged) {
			t.Errorf("version %d: %v", v, err)
		}
	}
	got, err := f.svc.AssistUpdate(f.ctx, f.staffA.ID.Hex(), mine.ID, models.FarmAssistUpdateRequest{Version: 1, FarmRequest: req})
	if err != nil || got.Version != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := f.svc.AssistUpdate(f.ctx, f.staffA.ID.Hex(), mine.ID, models.FarmAssistUpdateRequest{Version: 1, FarmRequest: req}); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("a stale second save: %v", err)
	}
}

func TestAssistFarmerSearchIsLimitedPerPerson(t *testing.T) {
	f := newFarmEnv(t)
	f.svc.SetLimit(&fixedCounter{}, 10)
	s := f.staffA.ID.Hex()
	var last error
	for i := 0; i < assistSearchPerMinute+2; i++ {
		_, last = f.svc.AssistFarmers(f.ctx, s, "abc")
	}
	if !errors.Is(last, ErrAssistSearchTooFast) {
		t.Errorf("limit: %v", last)
	}
	if _, err := f.svc.AssistFarmers(f.ctx, f.staffWith("c3@x.com", []string{models.PermFarmsVerify}).ID.Hex(), "abc"); err != nil {
		t.Errorf("another person is counted separately: %v", err)
	}
}

func TestWaitingQueueCursorOfAGoneFarmIsBad(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Gone", 0, 0)
	f.sent(f.farmer, "Other", 300, 0)
	decided := f.sent(f.farmer, "Decided", 600, 0)
	f.decide(decided, models.FarmVerified, f.staffA)
	for name, before := range map[string]string{"decided": decided.ID.Hex(), "unknown": bson.NewObjectID().Hex()} {
		if _, err := f.svc.TeamList(f.ctx, f.staffA.ID.Hex(), FarmListQuery{Status: "submitted", Before: before}); !errors.Is(err, repository.ErrBadCursor) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.TeamList(f.ctx, f.staffA.ID.Hex(), FarmListQuery{Status: "submitted", Before: farm.ID.Hex()}); err != nil {
		t.Errorf("a live cursor: %v", err)
	}
}
