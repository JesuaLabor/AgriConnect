package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/rotation"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func rotSvc(t *testing.T) (*RotationService, *FarmCalendarService) {
	t.Helper()
	cal, _ := calSvc(t)
	svc, err := NewRotationService(cal)
	if err != nil {
		t.Fatal(err)
	}
	return svc, cal
}

func TestPlanYear(t *testing.T) {
	now := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	for month, want := range map[int]int{1: 2027, 9: 2027, 10: 2026, 11: 2026, 12: 2026} {
		if got := planYear(now, month); got != want {
			t.Errorf("start month %d: year %d, want %d", month, got, want)
		}
	}
}

func TestRotationSuggestShapesTheAnswer(t *testing.T) {
	svc, _ := rotSvc(t)
	svc.now = func() time.Time { return time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC) }
	resp, err := svc.Suggest(models.RotationSuggestRequest{Goals: []string{"earn_more", "save_water", "build_soil"}, StartMonth: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Options) != suggestedOptions || resp.StartYear != 2027 || resp.StartMonth != 3 {
		t.Fatalf("%d options, year %d month %d", len(resp.Options), resp.StartYear, resp.StartMonth)
	}
	if resp.Reviewed || resp.Note == "" || resp.Disclaimer != models.RotationDisclaimer {
		t.Fatalf("the answer must carry the unreviewed state, the note and the disclaimer: %+v", resp)
	}
	for _, o := range resp.Options {
		if o.Why == nil || len(o.Steps) < 2 || o.Levels.WaterUse < 1 {
			t.Fatalf("incomplete option: %+v", o)
		}
	}
	for i := 1; i < len(resp.Options); i++ {
		if resp.Options[i-1].Score < resp.Options[i].Score {
			t.Fatal("options not best first")
		}
	}
	if _, err := svc.Suggest(models.RotationSuggestRequest{Goals: []string{"nope"}, StartMonth: 3}); !errors.Is(err, rotation.ErrInvalid) {
		t.Fatalf("bad goal: %v", err)
	}
}

// pickPlan takes the best plan for a start month and returns its crop keys.
func pickPlan(t *testing.T, svc *RotationService, month int) []string {
	t.Helper()
	resp, err := svc.Suggest(models.RotationSuggestRequest{Goals: []string{"earn_more"}, StartMonth: month})
	if err != nil || len(resp.Options) == 0 {
		t.Fatalf("no plan for month %d: %v", month, err)
	}
	var keys []string
	for _, s := range resp.Options[0].Steps {
		keys = append(keys, s.Crop)
	}
	return keys
}

func TestRotationApplyAddsPlantingAndHarvestWithServerDates(t *testing.T) {
	svc, cal := rotSvc(t)
	// the plan starts next month, so every date is in the future and none is replaced by "today"
	now := time.Now()
	start := int(now.Month())%12 + 1
	svc.now = time.Now
	keys := pickPlan(t, svc, start)
	farmer := bson.NewObjectID().Hex()
	got, err := svc.Apply(context.Background(), farmer, models.RotationApplyRequest{StartMonth: start, Crops: keys})
	if err != nil {
		t.Fatal(err)
	}
	if got.Skipped != 0 || len(got.Created) != 2*len(keys) {
		t.Fatalf("created %d skipped %d for %d crops", len(got.Created), got.Skipped, len(keys))
	}
	steps, _ := svc.data.Resolve(start, "", keys)
	year := planYear(now, start)
	for i, st := range steps {
		plant, harvest := got.Created[2*i], got.Created[2*i+1]
		wantPlant := time.Date(year, time.Month(start)+time.Month(st.StartIdx), 1, 0, 0, 0, 0, time.UTC)
		wantHarvest := time.Date(year, time.Month(start)+time.Month(st.StartIdx+st.Months), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
		if plant.Kind != models.ActivityPlanting || !plant.Date.Equal(wantPlant) || plant.Title != "Plant "+st.Name || plant.Crop != st.Name {
			t.Fatalf("planting %d: %+v, want %s", i, plant, wantPlant)
		}
		if harvest.Kind != models.ActivityHarvest || !harvest.Date.Equal(wantHarvest) || harvest.Title != "Harvest "+st.Name {
			t.Fatalf("harvest %d: %+v, want %s", i, harvest, wantHarvest)
		}
		if plant.Done || !plant.Date.Before(harvest.Date) {
			t.Fatalf("step %d: planting must be open and before its harvest", i)
		}
	}
	listed, _ := cal.List(context.Background(), farmer, "", "")
	if len(listed) != len(got.Created) {
		t.Fatalf("the calendar holds %d activities, want %d", len(listed), len(got.Created))
	}
	// another farmer's calendar is untouched
	if other, _ := cal.List(context.Background(), bson.NewObjectID().Hex(), "", ""); len(other) != 0 {
		t.Fatal("a plan leaked into another farmer's calendar")
	}
}

func TestRotationApplyStartingThisMonthPlantsFromToday(t *testing.T) {
	svc, _ := rotSvc(t)
	now := time.Now()
	start := int(now.Month())
	keys := pickPlan(t, svc, start)
	got, err := svc.Apply(context.Background(), bson.NewObjectID().Hex(), models.RotationApplyRequest{StartMonth: start, Crops: keys})
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if first := got.Created[0]; !first.Date.Equal(today) {
		t.Fatalf("first planting on %s, want today %s", first.Date, today)
	}
}

func TestRotationApplyTwiceAddsNothingNew(t *testing.T) {
	svc, cal := rotSvc(t)
	start := int(time.Now().Month())%12 + 1
	keys := pickPlan(t, svc, start)
	farmer := bson.NewObjectID().Hex()
	req := models.RotationApplyRequest{StartMonth: start, Crops: keys}
	first, err := svc.Apply(context.Background(), farmer, req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Apply(context.Background(), farmer, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Created) != 0 || second.Skipped != len(first.Created) {
		t.Fatalf("second press created %d, skipped %d; want 0 and %d", len(second.Created), second.Skipped, len(first.Created))
	}
	if listed, _ := cal.List(context.Background(), farmer, "", ""); len(listed) != len(first.Created) {
		t.Fatalf("calendar holds %d, want %d", len(listed), len(first.Created))
	}
}

func TestRotationApplyRefusesABadPlanAndStoresNothing(t *testing.T) {
	svc, cal := rotSvc(t)
	farmer := bson.NewObjectID().Hex()
	for name, req := range map[string]models.RotationApplyRequest{
		"same family":     {StartMonth: 1, Crops: []string{"yellow-corn", "white-corn"}},
		"unknown crop":    {StartMonth: 1, Crops: []string{"palay", "nope"}},
		"one crop":        {StartMonth: 1, Crops: []string{"palay"}},
		"bad month":       {StartMonth: 0, Crops: []string{"palay", "mungbean"}},
		"previous family": {StartMonth: 1, PreviousCrop: "palay", Crops: []string{"yellow-corn", "mungbean"}},
	} {
		if _, err := svc.Apply(context.Background(), farmer, req); !errors.Is(err, rotation.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if listed, _ := cal.List(context.Background(), farmer, "", ""); len(listed) != 0 {
		t.Fatalf("a refused plan stored %d activities", len(listed))
	}
}

func TestRotationApplyIsAllOrNothingAtTheCalendarCap(t *testing.T) {
	svc, cal := rotSvc(t)
	farmer := bson.NewObjectID().Hex()
	fid, _ := bson.ObjectIDFromHex(farmer)
	// leave room for only 1 more activity (the batch below needs more)
	pad := make([]*models.FarmActivity, repository.MaxFarmActivities-1)
	for i := range pad {
		pad[i] = &models.FarmActivity{FarmerID: fid, Kind: models.ActivityOther, Title: "x", Date: time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -400)}
	}
	if err := cal.repo.CreateMany(context.Background(), pad); err != nil {
		t.Fatal(err)
	}
	start := int(time.Now().Month())%12 + 1
	if _, err := svc.Apply(context.Background(), farmer, models.RotationApplyRequest{StartMonth: start, Crops: pickPlan(t, svc, start)}); !errors.Is(err, ErrActivityLimit) {
		t.Fatalf("err = %v, want ErrActivityLimit", err)
	}
	if n, _ := cal.repo.Count(context.Background(), fid); n != int64(repository.MaxFarmActivities-1) {
		t.Fatalf("calendar holds %d, want %d: part of the plan was stored", n, repository.MaxFarmActivities-1)
	}
}
