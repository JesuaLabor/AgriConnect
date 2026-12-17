package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func newFarm(farmer, tenant bson.ObjectID, status models.FarmStatus, bbox [4]float64) *models.Farm {
	return &models.Farm{FarmerID: farmer, TenantID: tenant, Name: "F", Status: status, Version: 1, BBox: bbox,
		Ring: [][2]float64{{125.1, 8.1}, {125.2, 8.1}, {125.2, 8.2}}, Place: models.PlaceCodes{BarangayCode: "B1"}}
}

func TestAFarmerReachesOnlyTheirOwnFarms(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	a, b := bson.NewObjectID(), bson.NewObjectID()
	fa, fb := newFarm(a, tenA, models.FarmDraft, [4]float64{}), newFarm(b, tenA, models.FarmDraft, [4]float64{})
	for _, f := range []*models.Farm{fa, fb} {
		if err := r.Create(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.GetByFarmer(ctx, a, fb.ID); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("another farmer's farm by id: %v", err)
	}
	if l, _ := r.ListByFarmer(ctx, a); len(l) != 1 || l[0].ID != fa.ID {
		t.Errorf("list %v", l)
	}
	if _, err := r.UpdateByFarmer(ctx, a, fb.ID, []models.FarmStatus{models.FarmDraft}, bson.M{"name": "x"}); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("update of another farmer's farm: %v", err)
	}
	if err := r.DeleteByFarmer(ctx, a, fb.ID, []models.FarmStatus{models.FarmDraft}); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("delete of another farmer's farm: %v", err)
	}
	if n, _ := r.CountByFarmer(ctx, a); n != 1 {
		t.Errorf("count %d", n)
	}
}

func TestAFarmerCannotChangeOrDeleteAFarmOutsideTheAllowedStatuses(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	a := bson.NewObjectID()
	f := newFarm(a, tenA, models.FarmSubmitted, [4]float64{})
	if err := r.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	if _, err := r.UpdateByFarmer(ctx, a, f.ID, []models.FarmStatus{models.FarmDraft, models.FarmRejected}, bson.M{"name": "x"}); !errors.Is(err, repository.ErrFarmChanged) {
		t.Errorf("editing a submitted farm: %v", err)
	}
	if err := r.DeleteByFarmer(ctx, a, f.ID, []models.FarmStatus{models.FarmDraft}); !errors.Is(err, repository.ErrFarmChanged) {
		t.Errorf("deleting a submitted farm: %v", err)
	}
	g, err := r.UpdateByFarmer(ctx, a, f.ID, []models.FarmStatus{models.FarmSubmitted}, bson.M{"name": "renamed"})
	if err != nil || g.Name != "renamed" {
		t.Errorf("%v %v", g, err)
	}
	if n, err := r.DeleteAllByFarmer(ctx, a); err != nil || n != 1 {
		t.Errorf("delete all: %d %v", n, err)
	}
}

func TestTheTeamReachesOnlyItsOwnMunicipalitysFarmsAndNeverADraft(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	sub, ver, draft := newFarm(bson.NewObjectID(), tenA, models.FarmSubmitted, [4]float64{}), newFarm(bson.NewObjectID(), tenA, models.FarmVerified, [4]float64{}), newFarm(bson.NewObjectID(), tenA, models.FarmDraft, [4]float64{})
	other := newFarm(bson.NewObjectID(), tenB, models.FarmSubmitted, [4]float64{})
	for _, f := range []*models.Farm{sub, ver, draft, other} {
		if err := r.Create(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	a, b := repository.ScopeOf(staffA), repository.ScopeOf(staffB)
	if _, err := r.GetScoped(ctx, b, sub.ID); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("another municipality's farm: %v", err)
	}
	if _, err := r.GetScoped(ctx, repository.ScopeOf(member), sub.ID); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("a member's scope: %v", err)
	}
	if _, err := r.GetScoped(ctx, a, sub.ID); err != nil {
		t.Errorf("own municipality: %v", err)
	}
	l, _ := r.ListScoped(ctx, a, repository.FarmFilter{})
	if len(l) != 2 {
		t.Errorf("the team should see the submitted and the verified farm only, got %d", len(l))
	}
	if l, _ := r.ListScoped(ctx, a, repository.FarmFilter{Status: models.FarmDraft}); len(l) != 0 {
		t.Error("a draft query must return nothing")
	}
	if l, _ := r.ListScoped(ctx, a, repository.FarmFilter{Status: models.FarmVerified}); len(l) != 1 || l[0].ID != ver.ID {
		t.Errorf("status filter %v", l)
	}
	if l, _ := r.ListScoped(ctx, a, repository.FarmFilter{BarangayCode: "nope"}); len(l) != 0 {
		t.Error("barangay filter")
	}
	if l, _ := r.ListScoped(ctx, a, repository.FarmFilter{Before: ver.ID}); len(l) != 1 || l[0].ID != sub.ID {
		t.Errorf("paging by id %v", l)
	}
	if l, _ := r.ListScoped(ctx, repository.ScopeOf(member), repository.FarmFilter{}); len(l) != 0 {
		t.Error("a member's scope lists nothing")
	}
	if l, _ := r.ListScoped(ctx, repository.ScopeOf(admin), repository.FarmFilter{}); len(l) != 3 {
		t.Errorf("the Platform Admin's scope reaches every municipality: %d", len(l))
	}
}

func TestDecideNeedsTheScopeTheStatusAndTheVersionAndOneWinnerTakesIt(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	f := newFarm(bson.NewObjectID(), tenA, models.FarmSubmitted, [4]float64{})
	if err := r.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	by := bson.NewObjectID()
	if _, err := r.Decide(ctx, repository.ScopeOf(staffB), f.ID, 1, models.FarmSubmitted, models.FarmVerified, by, "", now, nil); !errors.Is(err, repository.ErrFarmNotFound) {
		t.Errorf("another municipality decided: %v", err)
	}
	if _, err := r.Decide(ctx, repository.ScopeOf(staffA), f.ID, 2, models.FarmSubmitted, models.FarmVerified, by, "", now, nil); !errors.Is(err, repository.ErrFarmChanged) {
		t.Errorf("a stale version must not be verified: %v", err)
	}
	var wins, lost int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			to := models.FarmVerified
			if i%2 == 1 {
				to = models.FarmRejected
			}
			_, err := r.Decide(ctx, repository.ScopeOf(staffA), f.ID, 1, models.FarmSubmitted, to, by, "because", now, nil)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				wins++
			} else if errors.Is(err, repository.ErrFarmChanged) {
				lost++
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 || lost != 7 {
		t.Errorf("one decision must win: %d won, %d lost", wins, lost)
	}
	got, _ := r.GetScoped(ctx, repository.ScopeOf(staffA), f.ID)
	if got.DecidedBy != by || got.DecidedAt == nil || (got.Status != models.FarmVerified && got.Status != models.FarmRejected) {
		t.Errorf("%+v", got)
	}
	if _, err := r.Decide(ctx, repository.ScopeOf(staffA), f.ID, 1, models.FarmSubmitted, models.FarmVerified, by, "", now, nil); !errors.Is(err, repository.ErrFarmChanged) {
		t.Errorf("a decided farm cannot be decided again: %v", err)
	}
}

func TestOverlapCandidatesAreTheMunicipalitysOtherLiveFarmsNearby(t *testing.T) {
	ctx := context.Background()
	r := repository.NewFarmRepository(testdb.New(t))
	box := [4]float64{125.10, 8.10, 125.20, 8.20}
	self := newFarm(bson.NewObjectID(), tenA, models.FarmSubmitted, box)
	near := newFarm(bson.NewObjectID(), tenA, models.FarmVerified, [4]float64{125.15, 8.15, 125.25, 8.25})
	far := newFarm(bson.NewObjectID(), tenA, models.FarmVerified, [4]float64{126, 9, 126.1, 9.1})
	draft := newFarm(bson.NewObjectID(), tenA, models.FarmDraft, box)
	rejected := newFarm(bson.NewObjectID(), tenA, models.FarmRejected, box)
	elsewhere := newFarm(bson.NewObjectID(), tenB, models.FarmVerified, box)
	// one box clear of the field on a single side each: east, west, north, south (the other three sides still touch)
	var apart []*models.Farm
	for _, b := range [][4]float64{{125.30, 8.10, 125.40, 8.20}, {125.00, 8.10, 125.05, 8.20}, {125.10, 8.30, 125.20, 8.40}, {125.10, 8.00, 125.20, 8.05}} {
		apart = append(apart, newFarm(bson.NewObjectID(), tenA, models.FarmVerified, b))
	}
	for _, f := range append([]*models.Farm{self, near, far, draft, rejected, elsewhere}, apart...) {
		if err := r.Create(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.OverlapCandidates(ctx, repository.TenantScope(tenA), box, self.ID)
	if err != nil || len(got) != 1 || got[0].ID != near.ID {
		t.Errorf("%v %v", got, err)
	}
}
