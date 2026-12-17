package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ringAt is a rectangle size metres wide, east and north metres from (125.137421, 8.151357): distinctive digits so a test can look for them.
func ringAt(east, north, size float64) [][2]float64 {
	const mLon, mLat = 1 / 110200.0, 1 / 110600.0
	x0, y0 := 125.137421+east*mLon, 8.151357+north*mLat
	x1, y1 := x0+size*mLon, y0+size*mLat
	return [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
}

type farmEnv struct {
	*auditEnv
	svc    *FarmService
	repo   *repository.FarmRepository
	progs  *repository.ProgramRepository
	farmer *models.User // approved, tenant A
	other  *models.User // approved, tenant A, another farmer
	farmB  *models.User // approved, tenant B
}

func newFarmEnv(t *testing.T) *farmEnv {
	e := newAuditEnv(t)
	f := &farmEnv{auditEnv: e, repo: repository.NewFarmRepository(e.db), progs: repository.NewProgramRepository(e.db)}
	f.svc = NewFarmService(f.repo, e.users, e.audit)
	f.svc.SetPrograms(f.progs)
	f.svc.SetTenantRepo(e.tenants)
	f.svc.SetNotifier(repository.NewNotificationRepository(e.db), nil)
	f.farmer = e.approve(e.farmerA)
	f.farmB = e.approve(e.farmerB)
	f.other = e.approve(e.place(e.mk("fa2@x.com", "Flo", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil))
	return f
}

func (f *farmEnv) create(u *models.User, name string, ring [][2]float64) *models.Farm {
	f.t.Helper()
	farm, err := f.svc.Create(f.ctx, u.ID.Hex(), models.FarmRequest{Name: name, Ring: ring})
	if err != nil {
		f.t.Fatal(err)
	}
	return farm
}

func (f *farmEnv) submit(u *models.User, farm *models.Farm) *models.Farm {
	f.t.Helper()
	got, err := f.svc.Submit(f.ctx, u.ID.Hex(), farm.ID.Hex(), models.FarmSubmitRequest{AcceptShare: true})
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *farmEnv) decide(farm *models.Farm, to models.FarmStatus, by *models.User) {
	f.t.Helper()
	if _, err := f.repo.Decide(f.ctx, repository.ScopeOf(by), farm.ID, farm.Version, models.FarmSubmitted, to, by.ID, "because", time.Now(), nil); err != nil {
		f.t.Fatal(err)
	}
}

func isFarmInvalid(err error, want string) bool {
	var bad FarmInvalid
	return errors.As(err, &bad) && strings.Contains(bad.Error(), want)
}

func TestAFarmIsCreatedAsADraftFromTheStoredAccount(t *testing.T) {
	f := newFarmEnv(t)
	farm, err := f.svc.Create(f.ctx, f.farmer.ID.Hex(), models.FarmRequest{Name: "  North Field  ", Ring: ringAt(0, 0, 100), Crops: []string{" Rice ", "rice", "Corn", ""}})
	if err != nil {
		t.Fatal(err)
	}
	if farm.Status != models.FarmDraft || farm.Version != 1 || farm.Name != "North Field" || farm.FarmerID != f.farmer.ID || farm.TenantID != f.tenantA.ID {
		t.Errorf("%+v", farm)
	}
	if farm.AreaHa < 0.9 || farm.AreaHa > 1.1 || len(farm.Crops) != 2 || farm.Crops[0] != "Rice" || farm.Barangay != f.farmer.Barangay || farm.Place != f.farmer.PlaceCodes || farm.BBox == [4]float64{} {
		t.Errorf("derived fields: %+v", farm)
	}
	for _, c := range farm.Ring {
		if c[0] != round(c[0], 6) || c[1] != round(c[1], 6) {
			t.Errorf("the ring must be rounded to 6 decimals: %v", c)
		}
	}
	b, _ := json.Marshal(farm)
	for _, hidden := range []string{"tenantId", "checks", "consent", "bbox", "decidedBy"} {
		if strings.Contains(string(b), hidden) {
			t.Errorf("the owner's JSON carries %q: %s", hidden, b)
		}
	}
}

func TestOnlyTheOwnerReachesAFarm(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.create(f.farmer, "Mine", ringAt(0, 0, 100))
	other := f.other.ID.Hex()
	if _, err := f.svc.Get(f.ctx, other, farm.ID.Hex()); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, other, farm.ID.Hex(), models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := f.svc.Delete(f.ctx, other, farm.ID.Hex()); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("delete: %v", err)
	}
	if _, err := f.svc.Submit(f.ctx, other, farm.ID.Hex(), models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("submit: %v", err)
	}
	if _, err := f.svc.Get(f.ctx, f.farmer.ID.Hex(), "not-an-id"); !errors.Is(err, ErrFarmNotFound) {
		t.Errorf("a bad id is a missing farm: %v", err)
	}
	if l, _ := f.svc.List(f.ctx, other); len(l) != 0 {
		t.Errorf("another farmer's list: %v", l)
	}
	if l, _ := f.svc.List(f.ctx, f.farmer.ID.Hex()); len(l) != 1 {
		t.Errorf("own list: %v", l)
	}
}

func TestAFarmWithoutAMunicipalityOrWithBadValuesIsRefused(t *testing.T) {
	f := newFarmEnv(t)
	loner := f.approve(f.mk("loner@x.com", "Lo", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	if _, err := f.svc.Create(f.ctx, loner.ID.Hex(), models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmNoMunicipality) {
		t.Errorf("no tenant: %v", err)
	}
	long := strings.Repeat("x", 81)
	for name, req := range map[string]models.FarmRequest{
		"no name":      {Name: "  ", Ring: ringAt(0, 0, 100)},
		"long name":    {Name: long, Ring: ringAt(0, 0, 100)},
		"long crop":    {Name: "a", Ring: ringAt(0, 0, 100), Crops: []string{strings.Repeat("c", 41)}},
		"many crops":   {Name: "a", Ring: ringAt(0, 0, 100), Crops: []string{"a", "b", "c", "d", "e", "f"}},
		"two corners":  {Name: "a", Ring: ringAt(0, 0, 100)[:2]},
		"outside":      {Name: "a", Ring: [][2]float64{{10, 10}, {10.1, 10}, {10.1, 10.1}}},
		"too big":      {Name: "a", Ring: ringAt(0, 0, 1000)},
		"too small":    {Name: "a", Ring: ringAt(0, 0, 10)},
		"self-crossed": {Name: "a", Ring: [][2]float64{ringAt(0, 0, 100)[0], ringAt(0, 0, 100)[2], ringAt(0, 0, 100)[1], ringAt(0, 0, 100)[3]}},
	} {
		_, err := f.svc.Create(f.ctx, f.farmer.ID.Hex(), req)
		var bad FarmInvalid
		if !errors.As(err, &bad) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(bad.Error(), "125.1") || strings.Contains(bad.Error(), "8.15") {
			t.Errorf("%s: the refusal prints a coordinate: %s", name, bad)
		}
	}
	if l, _ := f.svc.List(f.ctx, f.farmer.ID.Hex()); len(l) != 0 {
		t.Errorf("%d refused farms were stored", len(l))
	}
}

func TestAFarmerKeepsAtMostTwentyFarms(t *testing.T) {
	f := newFarmEnv(t)
	for i := 0; i < models.MaxFarmsPerFarmer; i++ {
		f.create(f.farmer, fmt.Sprintf("F%d", i), ringAt(float64(i)*150, 0, 100))
	}
	if _, err := f.svc.Create(f.ctx, f.farmer.ID.Hex(), models.FarmRequest{Name: "one more", Ring: ringAt(0, 500, 100)}); !errors.Is(err, ErrFarmTooMany) {
		t.Errorf("%v", err)
	}
	if _, err := f.svc.Create(f.ctx, f.other.ID.Hex(), models.FarmRequest{Name: "mine", Ring: ringAt(0, 500, 100)}); err != nil {
		t.Errorf("another farmer is not limited by this one: %v", err)
	}
}

func TestSendingNeedsConsentAndFollowsTheStatusRules(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.create(f.farmer, "Mine", ringAt(0, 0, 100))
	id, me := farm.ID.Hex(), f.farmer.ID.Hex()
	if _, err := f.svc.Submit(f.ctx, me, id, models.FarmSubmitRequest{}); !errors.Is(err, ErrFarmNoConsent) {
		t.Errorf("without consent: %v", err)
	}
	if got, _ := f.svc.Get(f.ctx, me, id); got.Status != models.FarmDraft {
		t.Error("a refused submit changed the farm")
	}
	sent := f.submit(f.farmer, farm)
	if sent.Status != models.FarmSubmitted || sent.SubmittedAt == nil || sent.ConsentAt == nil || len(sent.Checks) != 5 {
		t.Errorf("%+v", sent)
	}
	if _, err := f.svc.Submit(f.ctx, me, id, models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("a second submit: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, me, id, models.FarmRequest{Name: "x", Ring: ringAt(0, 0, 100)}); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("editing a farm with the team: %v", err)
	}
	if err := f.svc.Delete(f.ctx, me, id); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("deleting a farm with the team: %v", err)
	}
	if f.count(models.AuditFarmSubmit, models.AuditOutcomeSuccess) != 1 {
		t.Error("the submit was not audited")
	}
}

func TestEditingAfterTheTeamsDecision(t *testing.T) {
	f := newFarmEnv(t)
	me := f.farmer.ID.Hex()
	staff := f.staffA

	// sent back: it can be edited (still sent back, version up for a new outline), then sent again, which clears the decision
	rej := f.submit(f.farmer, f.create(f.farmer, "R", ringAt(0, 0, 100)))
	f.decide(rej, models.FarmRejected, staff)
	got, err := f.svc.Update(f.ctx, me, rej.ID.Hex(), models.FarmRequest{Name: "R2", Ring: ringAt(0, 0, 120)})
	if err != nil || got.Status != models.FarmRejected || got.Version != 2 || got.Name != "R2" || got.DecisionNote != "because" {
		t.Errorf("%+v %v", got, err)
	}
	again := f.submit(f.farmer, got)
	if again.Status != models.FarmSubmitted || again.DecisionNote != "" || again.DecidedAt != nil || !again.DecidedBy.IsZero() {
		t.Errorf("a resubmitted farm keeps the old decision: %+v", again)
	}

	// verified: a new outline takes it back to a draft with a new version and no checks; a new name does not
	ver := f.submit(f.farmer, f.create(f.farmer, "V", ringAt(300, 0, 100)))
	f.decide(ver, models.FarmVerified, staff)
	named, err := f.svc.Update(f.ctx, me, ver.ID.Hex(), models.FarmRequest{Name: "V renamed", Ring: ver.Ring, Crops: []string{"Rice"}})
	if err != nil || named.Status != models.FarmVerified || named.Version != 1 || named.Name != "V renamed" {
		t.Errorf("a name change must leave it verified: %+v %v", named, err)
	}
	moved, err := f.svc.Update(f.ctx, me, ver.ID.Hex(), models.FarmRequest{Name: "V renamed", Ring: ringAt(300, 0, 130)})
	if err != nil || moved.Status != models.FarmDraft || moved.Version != 2 || len(moved.Checks) != 0 {
		t.Errorf("a new outline must send a verified farm back to a draft: %+v %v", moved, err)
	}
	if err := f.svc.Delete(f.ctx, me, ver.ID.Hex()); err != nil {
		t.Errorf("a draft can be deleted: %v", err)
	}

	// a verified farm and a sent-back one: deleting a verified farm is refused, a sent-back one is allowed
	keep := f.submit(f.farmer, f.create(f.farmer, "K", ringAt(600, 0, 100)))
	f.decide(keep, models.FarmVerified, staff)
	if err := f.svc.Delete(f.ctx, me, keep.ID.Hex()); !errors.Is(err, ErrFarmChanged) {
		t.Errorf("deleting a verified farm: %v", err)
	}
	if err := f.svc.Delete(f.ctx, me, again.ID.Hex()); !errors.Is(err, ErrFarmChanged) { // submitted again: with the team
		t.Errorf("%v", err)
	}
	gone := f.submit(f.farmer, f.create(f.farmer, "G", ringAt(900, 0, 100)))
	f.decide(gone, models.FarmRejected, staff)
	if err := f.svc.Delete(f.ctx, me, gone.ID.Hex()); err != nil {
		t.Errorf("a sent-back farm can be deleted: %v", err)
	}
	if f.count(models.AuditFarmDelete, models.AuditOutcomeSuccess) != 2 || f.count(models.AuditFarmUpdate, models.AuditOutcomeSuccess) < 3 {
		t.Error("updates and deletes must be audited")
	}
}

type fixedCounter struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *fixedCounter) Fail(_ context.Context, key string, _ time.Duration, _ time.Time) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[key]++
	return c.n[key], nil
}

func TestSubmissionsAreLimitedPerFarmerPerDay(t *testing.T) {
	f := newFarmEnv(t)
	f.svc.SetLimit(&fixedCounter{}, 2)
	var made []*models.Farm
	for i := 0; i < 3; i++ {
		made = append(made, f.create(f.farmer, fmt.Sprintf("F%d", i), ringAt(float64(i)*300, 0, 100)))
	}
	f.submit(f.farmer, made[0])
	f.submit(f.farmer, made[1])
	if _, err := f.svc.Submit(f.ctx, f.farmer.ID.Hex(), made[2].ID.Hex(), models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrFarmTooManySubmits) {
		t.Errorf("the third: %v", err)
	}
	if got, _ := f.svc.Get(f.ctx, f.farmer.ID.Hex(), made[2].ID.Hex()); got.Status != models.FarmDraft {
		t.Error("a refused submission changed the farm")
	}
	o := f.create(f.other, "O", ringAt(2000, 0, 100))
	f.submit(f.other, o) // the limit is per farmer
}

func TestASuspendedMunicipalityTakesNoNewFarms(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.create(f.farmer, "Mine", ringAt(0, 0, 100))
	if err := f.tenants.Update(f.ctx, f.tenantA.ID, bson.M{"status": models.TenantSuspended}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex(), models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrMunicipalityInactive) {
		t.Errorf("%v", err)
	}
}

func TestAFarmerWhoMovedMunicipalityCannotSendTheOldFarm(t *testing.T) {
	f := newFarmEnv(t)
	farm := f.create(f.farmer, "Mine", ringAt(0, 0, 100))
	if _, err := f.db.Collection("users").UpdateByID(f.ctx, f.farmer.ID, bson.M{"$set": bson.M{"tenant_id": f.tenantB.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex(), models.FarmSubmitRequest{AcceptShare: true}); !errors.Is(err, ErrFarmNoMunicipality) {
		t.Errorf("%v", err)
	}
}

func checkOf(farm *models.Farm, key string) models.FarmCheck {
	for _, c := range farm.Checks {
		if c.Key == key {
			return c
		}
	}
	return models.FarmCheck{}
}

func TestTheOverlapCheckFlagsSharedLandWithinTheMunicipalityOnly(t *testing.T) {
	f := newFarmEnv(t)
	f.submit(f.other, f.create(f.other, "Neighbour", ringAt(0, 0, 100))) // submitted: counts
	for name, c := range map[string]struct {
		east float64
		want string
	}{"half shared": {50, "flag"}, "fifteen percent shared": {85, "ok"}, "apart": {400, "ok"}, "a quarter shared": {75, "flag"}} {
		got := f.submit(f.farmer, f.create(f.farmer, name, ringAt(c.east, 0, 100)))
		if r := checkOf(got, "overlap").Result; r != c.want {
			t.Errorf("%s: overlap %q, want %q", name, r, c.want)
		}
		_, _ = f.repo.DeleteAllByFarmer(f.ctx, f.farmer.ID)
	}
	// the message never says whose land or where
	flagged := f.submit(f.farmer, f.create(f.farmer, "again", ringAt(50, 0, 100)))
	m := checkOf(flagged, "overlap").Message
	if !strings.Contains(m, "about 5") || strings.Contains(m, "Neighbour") || strings.Contains(m, "Flo") || strings.Contains(m, "125.") {
		t.Errorf("message %q", m)
	}
	// drafts, sent-back farms and other municipalities' farms do not count
	only := newFarmEnv(t)
	only.create(only.other, "Draft", ringAt(0, 0, 100))
	rej := only.submit(only.other, only.create(only.other, "Rejected", ringAt(0, 0, 100)))
	only.decide(rej, models.FarmRejected, only.staffA)
	farB := only.submit(only.farmB, only.create(only.farmB, "Other municipality", ringAt(0, 0, 100)))
	_ = farB
	if r := checkOf(only.submit(only.farmer, only.create(only.farmer, "Mine", ringAt(0, 0, 100))), "overlap").Result; r != "ok" {
		t.Errorf("a draft, a sent-back farm and another municipality must not count: %q", r)
	}
	// the farmer's own other farm counts
	own := newFarmEnv(t)
	own.submit(own.farmer, own.create(own.farmer, "First", ringAt(0, 0, 100)))
	if r := checkOf(own.submit(own.farmer, own.create(own.farmer, "Second", ringAt(10, 10, 100))), "overlap").Result; r != "flag" {
		t.Errorf("own farms count: %q", r)
	}
}

func TestTheSizeAndShapeChecks(t *testing.T) {
	f := newFarmEnv(t)
	if r := checkOf(f.submit(f.farmer, f.create(f.farmer, "A", ringAt(0, 0, 100))), "size").Result; r != "unavailable" {
		t.Errorf("no application: %q", r)
	}
	declare := func(ha float64) {
		if err := f.progs.CreateApplication(f.ctx, &models.ProgramApplication{ProgramID: bson.NewObjectID(), FarmerID: f.farmer.ID, FarmSizeHectares: ha, Status: models.ApplicationStatusSubmitted, SubmittedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	declare(1.0)
	if r := checkOf(f.submit(f.farmer, f.create(f.farmer, "B", ringAt(500, 0, 100))), "size").Result; r != "ok" {
		t.Errorf("1 ha drawn and declared: %q", r)
	}
	declare(5.0) // the latest application wins
	got := f.submit(f.farmer, f.create(f.farmer, "C", ringAt(1000, 0, 100)))
	if c := checkOf(got, "size"); c.Result != "flag" || !strings.Contains(c.Message, "5.00 ha") {
		t.Errorf("1 ha drawn, 5 ha declared: %+v", c)
	}
	if r := checkOf(f.submit(f.farmer, f.create(f.farmer, "thin", [][2]float64{ringAt(1500, 0, 100)[0], {ringAt(1500, 0, 100)[0][0] + 0.0045, ringAt(1500, 0, 100)[0][1]}, {ringAt(1500, 0, 100)[0][0] + 0.0045, ringAt(1500, 0, 100)[0][1] + 0.00009}, {ringAt(1500, 0, 100)[0][0], ringAt(1500, 0, 100)[0][1] + 0.00009}})), "shape").Result; r != "flag" {
		t.Errorf("a strip 500 m by 10 m: %q", r)
	}
	if r := checkOf(f.submit(f.farmer, f.create(f.farmer, "big", ringAt(2000, 0, 460))), "shape").Result; r != "flag" {
		t.Errorf("a 21 ha farm: %q", r)
	}
	if r := checkOf(got, "shape").Result; r != "ok" {
		t.Errorf("a normal square: %q", r)
	}
	if c := checkOf(got, "boundary"); c.Result != "unavailable" || checkOf(got, "valid_shape").Result != "ok" {
		t.Errorf("%+v", got.Checks)
	}
}

// The outline is a land location: it must not reach a log line, an audit entry, or a notification.
func TestTheOutlineNeverLeavesTheFarmRecord(t *testing.T) {
	f := newFarmEnv(t)
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	farm := f.create(f.farmer, "Privacy Farm", ringAt(0, 0, 100))
	farm, _ = f.svc.Update(f.ctx, f.farmer.ID.Hex(), farm.ID.Hex(), models.FarmRequest{Name: "Privacy Farm 2", Ring: ringAt(0, 0, 110)})
	sent := f.submit(f.farmer, farm)
	f.decide(sent, models.FarmRejected, f.staffA)
	_, _ = f.svc.Submit(f.ctx, f.farmer.ID.Hex(), "507f1f77bcf86cd799439011", models.FarmSubmitRequest{AcceptShare: true})
	_, _ = f.svc.Create(f.ctx, f.farmer.ID.Hex(), models.FarmRequest{Name: "bad", Ring: [][2]float64{{125.137421, 8.151357}, {125.1375, 8.1514}}})

	digits := []string{"137421", "151357"}
	out := buf.String()
	cur, err := f.db.Collection("audit_logs").Find(f.ctx, bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	var entries []bson.M
	_ = cur.All(f.ctx, &entries)
	if len(entries) == 0 {
		t.Fatal("no audit entries")
	}
	blob, _ := json.Marshal(entries)
	n, _ := f.db.Collection("notifications").CountDocuments(f.ctx, bson.M{"message": bson.M{"$regex": "137421|151357"}})
	for _, d := range digits {
		if strings.Contains(out, d) {
			t.Errorf("the log holds a coordinate (%s): %s", d, out)
		}
		if strings.Contains(string(blob), d) {
			t.Errorf("an audit entry holds a coordinate (%s)", d)
		}
	}
	if n != 0 {
		t.Error("a notification holds a coordinate")
	}
}

func TestDeletingTheAccountDeletesTheFarmsAndOnlyThose(t *testing.T) {
	f := newFarmEnv(t)
	f.create(f.farmer, "Mine", ringAt(0, 0, 100))
	keep := f.create(f.other, "Theirs", ringAt(300, 0, 100))
	if err := repository.NewAnonymizeRepository(f.db).Anonymize(f.ctx, f.farmer.ID, "unusable", time.Now()); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.repo.ListByFarmer(f.ctx, f.farmer.ID); len(l) != 0 {
		t.Errorf("the deleted account's farms stayed: %d", len(l))
	}
	if got, err := f.repo.GetByFarmer(f.ctx, f.other.ID, keep.ID); err != nil || got.Name != "Theirs" {
		t.Errorf("another farmer's farm was touched: %v", err)
	}
}
