package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (f *farmEnv) sent(u *models.User, name string, e, n float64) *models.Farm {
	f.t.Helper()
	return f.submit(u, f.create(u, name, ringAt(e, n, 100)))
}

// staffWith is an approved staff member of municipality A with exactly these permissions.
func (f *farmEnv) staffWith(email string, perms []string) *models.User {
	u := f.mk(email, "Sam", models.RoleLGUStaff, models.StatusApproved, region, province, "Malaybalay")
	return f.place(u, f.tenantA, append([]string{}, perms...))
}

func TestOnlyVerifiersReachTheTeamFarms(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	noPerm := f.staffWith("noperm@x.com", []string{models.PermProgramsManage})
	verifier := f.staffWith("ver@x.com", []string{models.PermFarmsVerify})
	for name, u := range map[string]*models.User{"staff without the permission": noPerm, "the Platform Admin": f.super, "a farmer": f.farmer} {
		id := u.ID.Hex()
		if _, err := f.svc.TeamList(f.ctx, id, FarmListQuery{}); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s list: %v", name, err)
		}
		if _, err := f.svc.TeamGet(f.ctx, id, farm.ID.Hex()); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s get: %v", name, err)
		}
		if _, err := f.svc.Verify(f.ctx, id, farm.ID.Hex(), 1, ""); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s verify: %v", name, err)
		}
		if _, err := f.svc.Reject(f.ctx, id, farm.ID.Hex(), 1, "no reason"); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s reject: %v", name, err)
		}
		if _, err := f.svc.PendingCount(f.ctx, id); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s count: %v", name, err)
		}
		if _, _, _, err := f.svc.ExportFarms(f.ctx, id, "csv", ""); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s export: %v", name, err)
		}
	}
	if got, _ := f.repo.GetByFarmer(f.ctx, f.farmer.ID, farm.ID); got.Status != models.FarmSubmitted {
		t.Error("a refused person changed the farm")
	}
	for _, u := range []*models.User{verifier, f.staffA} {
		if l, err := f.svc.TeamList(f.ctx, u.ID.Hex(), FarmListQuery{}); err != nil || len(l) != 1 {
			t.Errorf("verifier list: %v %v", l, err)
		}
	}
	// the municipality's administrator holds it implicitly
	admin := f.approve(f.mk("tadmin@x.com", "Ad", models.RoleTenantAdmin, models.StatusPending, region, province, "Malaybalay"))
	admin = f.place(admin, f.tenantA, nil)
	if n, err := f.svc.PendingCount(f.ctx, admin.ID.Hex()); err != nil || n != 1 {
		t.Errorf("tenant admin: %d %v", n, err)
	}
}

func TestAnotherMunicipalitysTeamSeesNothing(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	b := f.staffB.ID.Hex()
	if l, _ := f.svc.TeamList(f.ctx, b, FarmListQuery{}); len(l) != 0 {
		t.Errorf("another municipality's list: %v", l)
	}
	if n, _ := f.svc.PendingCount(f.ctx, b); n != 0 {
		t.Errorf("count %d", n)
	}
	if _, err := f.svc.TeamGet(f.ctx, b, farm.ID.Hex()); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, b, farm.ID.Hex(), 1, ""); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("verify: %v", err)
	}
	if _, err := f.svc.Reject(f.ctx, b, farm.ID.Hex(), 1, "reason here"); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("reject: %v", err)
	}
	if data, _, _, err := f.svc.ExportFarms(f.ctx, b, "geojson", "submitted"); err != nil || strings.Contains(string(data), "Mine") {
		t.Errorf("export leaks: %v %s", err, data)
	}
}

func TestADraftIsInvisibleToTheTeam(t *testing.T) {
	f := newFarmEnv(t)
	draft := f.create(f.farmer, "Secret draft", ringAt(0, 0, 100))
	s := f.staffA.ID.Hex()
	if l, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{}); len(l) != 0 {
		t.Errorf("list: %v", l)
	}
	if l, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{Status: "draft"}); len(l) != 0 {
		t.Errorf("status=draft: %v", l)
	}
	if _, err := f.svc.TeamGet(f.ctx, s, draft.ID.Hex()); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, s, draft.ID.Hex(), 1, ""); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("verify: %v", err)
	}
	if n, _ := f.svc.PendingCount(f.ctx, s); n != 0 {
		t.Errorf("count %d", n)
	}
	if _, err := f.svc.TeamList(f.ctx, s, FarmListQuery{Status: "bogus"}); err == nil {
		t.Error("an unknown status was accepted")
	}
}

func TestVerifyAndRejectTellTheFarmerAndAreAudited(t *testing.T) {
	f := newFarmEnv(t)
	a, b := f.sent(f.farmer, "Good farm", 0, 0), f.sent(f.other, "Odd farm", 500, 0)
	s := f.staffA.ID.Hex()

	if _, err := f.svc.Reject(f.ctx, s, b.ID.Hex(), b.Version, "ab"); !isFarmInvalid(err, "reason") {
		t.Errorf("a short reason: %v", err)
	}
	if _, err := f.svc.Reject(f.ctx, s, b.ID.Hex(), b.Version, strings.Repeat("x", 301)); !isFarmInvalid(err, "reason") {
		t.Errorf("a long reason: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, s, a.ID.Hex(), a.Version, "2999-01-01"); !isFarmInvalid(err, "visit") {
		t.Errorf("a future visit: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, s, a.ID.Hex(), a.Version, "not a date"); !isFarmInvalid(err, "visit") {
		t.Errorf("a bad visit: %v", err)
	}
	if got, _ := f.repo.GetByFarmer(f.ctx, f.farmer.ID, a.ID); got.Status != models.FarmSubmitted {
		t.Fatal("a refused request decided the farm")
	}

	ok, err := f.svc.Verify(f.ctx, s, a.ID.Hex(), a.Version, "2026-12-01")
	if err != nil || ok.Status != models.FarmVerified || ok.Visited == nil || ok.DecidedAt == nil || ok.FarmerName == "" {
		t.Fatalf("%+v %v", ok, err)
	}
	rej, err := f.svc.Reject(f.ctx, s, b.ID.Hex(), b.Version, "  The outline sits on the river  ")
	if err != nil || rej.Status != models.FarmRejected || rej.DecisionNote != "The outline sits on the river" {
		t.Fatalf("%+v %v", rej, err)
	}
	// a decided farm cannot be decided again
	if _, err := f.svc.Verify(f.ctx, s, b.ID.Hex(), b.Version, ""); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("verify a sent-back farm: %v", err)
	}
	if _, err := f.svc.Reject(f.ctx, s, a.ID.Hex(), a.Version, "changed my mind"); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("reject a verified farm: %v", err)
	}
	// the farmer reads the status and the reason, but not the checks
	mine, _ := f.svc.Get(f.ctx, f.other.ID.Hex(), b.ID.Hex())
	mj, _ := json.Marshal(mine)
	if mine.Status != models.FarmRejected || mine.DecisionNote != "The outline sits on the river" || strings.Contains(string(mj), "checks") {
		t.Errorf("%s", mj)
	}

	// audit: one entry each, the reason in the note, no outline anywhere
	if f.count(models.AuditFarmVerify, models.AuditOutcomeSuccess) != 1 || f.count(models.AuditFarmReject, models.AuditOutcomeSuccess) != 1 {
		t.Error("decisions must be audited once each")
	}
	cur, _ := f.db.Collection("audit_logs").Find(f.ctx, bson.M{"action": bson.M{"$in": bson.A{models.AuditFarmVerify, models.AuditFarmReject}}})
	var entries []bson.M
	_ = cur.All(f.ctx, &entries)
	blob, _ := json.Marshal(entries)
	if !strings.Contains(string(blob), "river") || strings.Contains(string(blob), "137421") || strings.Contains(string(blob), "151357") {
		t.Errorf("audit text: %s", blob)
	}

	// notifications: one each, a link to the farmer's page, no coordinate
	for who, want := range map[*models.User]string{f.farmer: "Good farm", f.other: "river"} {
		cur, _ := f.db.Collection("notifications").Find(f.ctx, bson.M{"user_id": who.ID, "link": "/farms"})
		var ns []models.Notification
		_ = cur.All(f.ctx, &ns)
		if len(ns) != 1 || !strings.Contains(ns[0].Message, want) || strings.Contains(ns[0].Message, "137421") || ns[0].Type != models.NotifTypeSystem {
			t.Errorf("notification for %s: %+v", who.FirstName, ns)
		}
	}
}

func TestADecisionOnAnOldVersionIsRefused(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	// the farmer was sent back, changed the outline and sent it again: version 2
	f.decide(farm, models.FarmRejected, f.staffA)
	edited, err := f.svc.Update(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex(), models.FarmRequest{Name: "Mine", Ring: ringAt(0, 0, 130)})
	if err != nil {
		t.Fatal(err)
	}
	f.submit(f.farmer, edited)
	if _, err := f.svc.Verify(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex(), 1, ""); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("verifying the version that was looked at before the edit: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex(), 2, ""); err != nil {
		t.Errorf("the current version: %v", err)
	}
}

func TestTwoVerifiersDecidingAtOnceHaveOneWinner(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	var wins, changed, other int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = f.svc.Verify(f.ctx, f.staffA.ID.Hex(), farm.ID.Hex(), 1, "")
			} else {
				_, err = f.svc.Reject(f.ctx, f.staffA2.ID.Hex(), farm.ID.Hex(), 1, "not right")
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrFarmChanged):
				changed++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 || changed != 7 || other != 0 {
		t.Errorf("wins %d changed %d other %d", wins, changed, other)
	}
	if n := f.count(models.AuditFarmVerify, models.AuditOutcomeSuccess) + f.count(models.AuditFarmReject, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("%d decisions audited, want 1", n)
	}
	cur, _ := f.db.Collection("notifications").Find(f.ctx, bson.M{"user_id": f.farmer.ID, "link": "/farms"})
	var ns []models.Notification
	_ = cur.All(f.ctx, &ns)
	if len(ns) != 1 {
		t.Errorf("%d notifications, want 1", len(ns))
	}
}

func TestTheFirstPageOfTheListIsAuditedOnce(t *testing.T) {
	f := newFarmEnv(t)
	a := f.sent(f.farmer, "A", 0, 0)
	f.sent(f.other, "B", 500, 0)
	s := f.staffA.ID.Hex()
	page, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{Limit: 1})
	if len(page) != 1 || page[0].Name != "B" {
		t.Fatalf("newest first: %+v", page)
	}
	next, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{Limit: 1, Before: page[0].ID})
	if len(next) != 1 || next[0].ID != a.ID.Hex() {
		t.Fatalf("second page: %+v", next)
	}
	if n := f.count(models.AuditFarmListView, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("%d list_view entries, want 1 (paging is not a new view)", n)
	}
	if byBarangay, _ := f.svc.TeamList(f.ctx, s, FarmListQuery{BarangayCode: "no-such-code"}); len(byBarangay) != 0 {
		t.Errorf("barangay filter: %v", byBarangay)
	}
	if _, err := f.svc.TeamList(f.ctx, s, FarmListQuery{Before: "x"}); err == nil {
		t.Error("a bad cursor was accepted")
	}
	if page[0].Checks == nil || page[0].Centroid == [2]float64{} || len(page[0].Ring) < 3 || page[0].FarmerName == "" {
		t.Errorf("the team's view lacks checks, centroid, outline or name: %+v", page[0])
	}
}

func TestTheCSVExportIsSafeAndHasNoOutline(t *testing.T) {
	f := newFarmEnv(t)
	evil := f.farmer
	if err := f.users.Update(f.ctx, evil.ID, bson.M{"first_name": "+1", "last_name": "Cruz"}); err != nil {
		t.Fatal(err)
	}
	farm := f.sent(evil, "=cmd|' /C calc'!A0", 0, 0)
	other := f.sent(f.other, "Plain", 500, 0)
	f.decide(farm, models.FarmVerified, f.staffA)
	f.decide(other, models.FarmRejected, f.staffA)

	data, name, ctype, err := f.svc.ExportFarms(f.ctx, f.staffA.ID.Hex(), "csv", "")
	if err != nil || !strings.HasSuffix(name, ".csv") || !strings.HasPrefix(ctype, "text/csv") {
		t.Fatalf("%v %s %s", err, name, ctype)
	}
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Error("no byte order mark")
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %d (only the verified farm by default): %v", len(rows), err)
	}
	row := rows[1]
	if row[1] != "'=cmd|' /C calc'!A0" || row[2] != "'+1 Cruz" {
		t.Errorf("formula injection not neutralised: %q %q", row[1], row[2])
	}
	if row[6] != "verified" || row[8] == "" || row[9] == "" || len(row) != 10 {
		t.Errorf("%v", row)
	}
	if strings.Contains(string(data), "137421") && !strings.Contains(row[8], "125.1") {
		t.Error("only the centroid may appear")
	}
	if n := f.count(models.AuditFarmExport, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("%d export entries", n)
	}
	if _, _, _, err := f.svc.ExportFarms(f.ctx, f.staffA.ID.Hex(), "xml", ""); err == nil {
		t.Error("a bad format was accepted")
	}
}

func TestTheGeoJSONExportIsValid(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	f.decide(farm, models.FarmVerified, f.staffA)
	data, name, ctype, err := f.svc.ExportFarms(f.ctx, f.staffA.ID.Hex(), "geojson", "verified")
	if err != nil || !strings.HasSuffix(name, ".geojson") || ctype != "application/geo+json" {
		t.Fatalf("%v %s %s", err, name, ctype)
	}
	var fc struct {
		Type     string `json:"type"`
		Features []struct {
			Geometry struct {
				Type        string         `json:"type"`
				Coordinates [][][2]float64 `json:"coordinates"`
			} `json:"geometry"`
			Properties map[string]any `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(data, &fc); err != nil || fc.Type != "FeatureCollection" || len(fc.Features) != 1 {
		t.Fatalf("%v %s", err, data)
	}
	ring := fc.Features[0].Geometry.Coordinates[0]
	if fc.Features[0].Geometry.Type != "Polygon" || len(ring) != 5 || ring[0] != ring[4] {
		t.Errorf("the ring must be closed: %v", ring)
	}
	if ring[0][0] < 125 || ring[0][0] > 126 || ring[0][1] < 8 || ring[0][1] > 9 {
		t.Errorf("coordinates must be [longitude, latitude]: %v", ring[0])
	}
	if fc.Features[0].Properties["name"] != "Mine" || fc.Features[0].Properties["status"] != "verified" {
		t.Errorf("%v", fc.Features[0].Properties)
	}
}

func TestTheOutlineStaysOutOfTheLogDuringADecision(t *testing.T) {
	f := newFarmEnv(t)
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	s := f.staffA.ID.Hex()
	_, _ = f.svc.TeamList(f.ctx, s, FarmListQuery{})
	_, _ = f.svc.TeamGet(f.ctx, s, farm.ID.Hex())
	_, _ = f.svc.Reject(f.ctx, s, farm.ID.Hex(), 1, "needs a redraw")
	_, _, _, _ = f.svc.ExportFarms(f.ctx, s, "geojson", "rejected")
	if strings.Contains(buf.String(), "137421") || strings.Contains(buf.String(), "151357") {
		t.Errorf("the log holds a coordinate: %s", buf.String())
	}
	_ = time.Now
}

func TestAnExportHoldsAtMostTheRowCap(t *testing.T) {
	f := newFarmEnv(t)
	old := farmExportMaxRows
	farmExportMaxRows = 1
	defer func() { farmExportMaxRows = old }()
	f.decide(f.sent(f.farmer, "One", 0, 0), models.FarmVerified, f.staffA)
	f.decide(f.sent(f.other, "Two", 500, 0), models.FarmVerified, f.staffA)
	data, _, _, err := f.svc.ExportFarms(f.ctx, f.staffA.ID.Hex(), "geojson", "")
	if err != nil || strings.Count(string(data), `"type":"Feature",`) != 1 {
		t.Errorf("%v %s", err, data)
	}
}

func TestThePlatformAdminHasNoFarmAccessEvenWithATenant(t *testing.T) {
	f := newFarmEnv(t)
	f.sent(f.farmer, "Mine", 0, 0)
	if _, err := f.db.Collection("users").UpdateByID(f.ctx, f.super.ID, bson.M{"$set": bson.M{"tenant_id": f.tenantA.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.TeamList(f.ctx, f.super.ID.Hex(), FarmListQuery{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("%v", err)
	}
}

// Who may and whether the farm exists are judged before anything about the request, so a probe learns nothing from a validation message.
func TestAuthorityAndExistenceComeBeforeValidation(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Mine", 0, 0)
	noPerm := f.staffWith("noperm2@x.com", []string{models.PermProgramsManage})
	if _, err := f.svc.Reject(f.ctx, noPerm.ID.Hex(), farm.ID.Hex(), 1, ""); !errors.Is(err, ErrForbidden) {
		t.Errorf("no permission, empty reason: %v", err)
	}
	if _, err := f.svc.Reject(f.ctx, f.staffB.ID.Hex(), farm.ID.Hex(), 1, ""); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("another municipality, empty reason: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, f.staffB.ID.Hex(), farm.ID.Hex(), 1, "garbage"); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("another municipality, bad visit day: %v", err)
	}
	if _, err := f.svc.Reject(f.ctx, f.staffA.ID.Hex(), "nope", 1, ""); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("malformed id, empty reason: %v", err)
	}
}

func TestRevokeWithdrawsAVerificationWithAReason(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.sent(f.farmer, "Revoked farm", 0, 0)
	s := f.staffA.ID.Hex()
	if _, err := f.svc.Revoke(f.ctx, s, farm.ID.Hex(), farm.Version, "not verified yet"); !errors.Is(err, ErrFarmChanged) {
		t.Fatalf("revoking a farm that is only submitted: %v", err)
	}
	if _, err := f.svc.Verify(f.ctx, s, farm.ID.Hex(), farm.Version, ""); err != nil {
		t.Fatal(err)
	}
	noPerm := f.staffWith("norevoke@x.com", []string{models.PermProgramsManage})
	if _, err := f.svc.Revoke(f.ctx, noPerm.ID.Hex(), farm.ID.Hex(), farm.Version, "valid reason"); !errors.Is(err, ErrForbidden) {
		t.Errorf("no permission: %v", err)
	}
	if _, err := f.svc.Revoke(f.ctx, f.staffB.ID.Hex(), farm.ID.Hex(), farm.Version, "valid reason"); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("another municipality: %v", err)
	}
	if _, err := f.svc.Revoke(f.ctx, s, farm.ID.Hex(), farm.Version, "ab"); !isFarmInvalid(err, "reason") {
		t.Errorf("short reason: %v", err)
	}
	if _, err := f.svc.Revoke(f.ctx, s, farm.ID.Hex(), farm.Version+1, "valid reason"); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("stale version: %v", err)
	}
	got, err := f.svc.Revoke(f.ctx, s, farm.ID.Hex(), farm.Version, "  The title was not shown  ")
	if err != nil || got.Status != models.FarmRejected || got.DecisionNote != "The title was not shown" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := f.svc.Revoke(f.ctx, s, farm.ID.Hex(), farm.Version, "again please"); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("revoking twice: %v", err)
	}
	if f.count(models.AuditFarmRevoke, models.AuditOutcomeSuccess) != 1 {
		t.Error("the revoke must be audited once")
	}
	cur, _ := f.db.Collection("audit_logs").Find(f.ctx, bson.M{"action": models.AuditFarmRevoke})
	var entries []bson.M
	_ = cur.All(f.ctx, &entries)
	blob, _ := json.Marshal(entries)
	if !strings.Contains(string(blob), "title was not shown") || strings.Contains(string(blob), "137421") {
		t.Errorf("audit: %s", blob)
	}
	cur, _ = f.db.Collection("notifications").Find(f.ctx, bson.M{"user_id": f.farmer.ID, "link": "/farms", "title": "Your farm's verification was withdrawn"})
	var ns []models.Notification
	_ = cur.All(f.ctx, &ns)
	if len(ns) != 1 || !strings.Contains(ns[0].Message, "Revoked farm") || strings.Contains(ns[0].Message, "137421") {
		t.Errorf("notification: %+v", ns)
	}
	// the farmer can fix it and send it again
	if _, err := f.svc.Submit(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex(), models.FarmSubmitRequest{AcceptShare: true}); err != nil {
		t.Errorf("resend after a revoke: %v", err)
	}
}
