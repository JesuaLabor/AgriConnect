package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func calReq() models.FarmActivityRequest {
	return models.FarmActivityRequest{Kind: models.ActivityPlanting, Title: "Plant tomatoes", Date: time.Now().AddDate(0, 0, 3).Format("2006-01-02")}
}

func calSvc(t *testing.T) (*FarmCalendarService, *auditEnv) {
	e := newAuditEnv(t)
	return NewFarmCalendarService(repository.NewFarmActivityRepository(e.db)), e
}

func isInvalid(err error, want string) bool {
	var bad ActivityInvalid
	return errors.As(err, &bad) && strings.Contains(bad.Error(), want)
}

// Every rule of a new activity, one at a time; a refused one is not stored.
func TestFarmActivityRules(t *testing.T) {
	svc, e := calSvc(t)
	farmer := bson.NewObjectID().Hex()
	cases := []struct {
		name string
		mod  func(*models.FarmActivityRequest)
		want string
	}{
		{"unknown kind", func(r *models.FarmActivityRequest) { r.Kind = "party" }, "kind of activity"},
		{"no kind", func(r *models.FarmActivityRequest) { r.Kind = "" }, "kind of activity"},
		{"blank title", func(r *models.FarmActivityRequest) { r.Title = "  " }, "title is required"},
		{"long title", func(r *models.FarmActivityRequest) { r.Title = strings.Repeat("x", 121) }, "at most 120"},
		{"long notes", func(r *models.FarmActivityRequest) { r.Notes = strings.Repeat("x", 501) }, "at most 500"},
		{"long crop", func(r *models.FarmActivityRequest) { r.Crop = strings.Repeat("x", 81) }, "at most 80"},
		{"no date", func(r *models.FarmActivityRequest) { r.Date = "" }, "date must look like"},
		{"bad date", func(r *models.FarmActivityRequest) { r.Date = "September 25" }, "date must look like"},
		{"too far back", func(r *models.FarmActivityRequest) { r.Date = time.Now().AddDate(-3, 0, 0).Format("2006-01-02") }, "within the last 2 years"},
		{"too far ahead", func(r *models.FarmActivityRequest) { r.Date = time.Now().AddDate(4, 0, 0).Format("2006-01-02") }, "next 3 years"},
	}
	for _, c := range cases {
		r := calReq()
		c.mod(&r)
		if _, err := svc.Create(e.ctx, farmer, r); !isInvalid(err, c.want) {
			t.Errorf("%s: %v, want a refusal containing %q", c.name, err, c.want)
		}
	}
	if list, _ := svc.List(e.ctx, farmer, "", ""); len(list) != 0 {
		t.Errorf("%d refused activities were stored", len(list))
	}
	// a good one is stored tidied; the past (finished work) is fine
	r := calReq()
	r.Title, r.Notes, r.Crop = "  Plant tomatoes  ", " north field ", " Tomato "
	got, err := svc.Create(e.ctx, farmer, r)
	if err != nil || got.Title != "Plant tomatoes" || got.Notes != "north field" || got.Crop != "Tomato" || got.Done {
		t.Fatalf("created %+v (%v)", got, err)
	}
	r.Date = time.Now().AddDate(0, -1, 0).Format("2006-01-02")
	if _, err := svc.Create(e.ctx, farmer, r); err != nil {
		t.Errorf("a date last month: %v", err)
	}
}

// One farmer never reaches another's activity: list, edit, mark done and delete all answer "not found".
func TestFarmCalendarIsPrivateToItsFarmer(t *testing.T) {
	svc, e := calSvc(t)
	mine, other := bson.NewObjectID().Hex(), bson.NewObjectID().Hex()
	a, err := svc.Create(e.ctx, mine, calReq())
	if err != nil {
		t.Fatal(err)
	}
	id := a.ID.Hex()
	if list, _ := svc.List(e.ctx, other, "", ""); len(list) != 0 {
		t.Error("another farmer's list shows my activity")
	}
	if _, err := svc.Update(e.ctx, other, id, calReq()); !errors.Is(err, ErrActivityNotFound) {
		t.Errorf("update by another farmer: %v", err)
	}
	if _, err := svc.SetDone(e.ctx, other, id, true); !errors.Is(err, ErrActivityNotFound) {
		t.Errorf("mark done by another farmer: %v", err)
	}
	if err := svc.Delete(e.ctx, other, id); !errors.Is(err, ErrActivityNotFound) {
		t.Errorf("delete by another farmer: %v", err)
	}
	if err := svc.Delete(e.ctx, mine, "not-an-id"); !errors.Is(err, ErrActivityNotFound) {
		t.Errorf("a malformed id: %v", err)
	}
	// untouched by all of that
	list, _ := svc.List(e.ctx, mine, "", "")
	if len(list) != 1 || list[0].Done || list[0].Title != "Plant tomatoes" {
		t.Errorf("my activity changed: %+v", list)
	}
}

// Edit keeps the done state; done and undone set and clear the time; delete removes it.
func TestFarmActivityEditDoneAndDelete(t *testing.T) {
	svc, e := calSvc(t)
	farmer := bson.NewObjectID().Hex()
	a, _ := svc.Create(e.ctx, farmer, calReq())
	id := a.ID.Hex()
	done, err := svc.SetDone(e.ctx, farmer, id, true)
	if err != nil || !done.Done || done.DoneAt == nil {
		t.Fatalf("done: %+v (%v)", done, err)
	}
	r := calReq()
	r.Kind, r.Title = models.ActivityHarvest, "Harvest tomatoes"
	edited, err := svc.Update(e.ctx, farmer, id, r)
	if err != nil || edited.Title != "Harvest tomatoes" || edited.Kind != models.ActivityHarvest || !edited.Done {
		t.Fatalf("edit: %+v (%v)", edited, err)
	}
	if _, err := svc.Update(e.ctx, farmer, id, models.FarmActivityRequest{}); err == nil {
		t.Error("an edit must be checked like a new activity")
	}
	undone, err := svc.SetDone(e.ctx, farmer, id, false)
	if err != nil || undone.Done || undone.DoneAt != nil {
		t.Fatalf("undone: %+v (%v)", undone, err)
	}
	if err := svc.Delete(e.ctx, farmer, id); err != nil {
		t.Fatal(err)
	}
	if list, _ := svc.List(e.ctx, farmer, "", ""); len(list) != 0 {
		t.Error("the deleted activity is still listed")
	}
}

// The range is by day (both ends included), the list is oldest first, and a bad range is refused.
func TestFarmCalendarRangeAndOrder(t *testing.T) {
	svc, e := calSvc(t)
	farmer := bson.NewObjectID().Hex()
	// dates relative to today, so the rolling window of Create never rejects them: the first and last day of the current month, a day before and a day after
	first := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.UTC)
	mid := first.AddDate(0, 0, 14)
	days := map[string]time.Time{"before": first.AddDate(0, 0, -1), "first": first, "mid": mid, "after": first.AddDate(0, 1, 0)}
	for name, d := range days {
		r := calReq()
		r.Title, r.Date = name, d.Format("2006-01-02")
		if _, err := svc.Create(e.ctx, farmer, r); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(e.ctx, farmer, first.Format("2006-01-02"), first.AddDate(0, 1, -1).Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range list {
		got = append(got, a.Title)
	}
	if strings.Join(got, ",") != "first,mid" {
		t.Errorf("this month: %v", got)
	}
	if all, _ := svc.List(e.ctx, farmer, "", ""); len(all) != 4 || all[0].Title != "before" || all[3].Title != "after" {
		t.Errorf("all, oldest first: %+v", all)
	}
	if _, err := svc.List(e.ctx, farmer, "2026-13-01", ""); !errors.Is(err, ErrBadFinancialRange) {
		t.Errorf("a bad range: %v", err)
	}
}

// Marking done twice keeps the first completion time; an edit may keep an old date; an unknown activity is not found.
func TestFarmActivityDoneIsIdempotentAndOldOnesCanBeEdited(t *testing.T) {
	svc, e := calSvc(t)
	farmer := bson.NewObjectID().Hex()
	a, _ := svc.Create(e.ctx, farmer, calReq())
	id := a.ID.Hex()
	first, err := svc.SetDone(e.ctx, farmer, id, true)
	if err != nil || first.DoneAt == nil {
		t.Fatalf("%+v %v", first, err)
	}
	time.Sleep(5 * time.Millisecond)
	second, err := svc.SetDone(e.ctx, farmer, id, true)
	if err != nil || second.DoneAt == nil || !second.DoneAt.Equal(*first.DoneAt) {
		t.Errorf("a second done changed the completion time: %v then %v (%v)", first.DoneAt, second.DoneAt, err)
	}
	if again, err := svc.SetDone(e.ctx, farmer, id, false); err != nil || again.Done {
		t.Fatalf("undo: %+v %v", again, err)
	}
	if again, err := svc.SetDone(e.ctx, farmer, id, false); err != nil || again.Done {
		t.Errorf("undo twice: %+v %v", again, err)
	}
	if _, err := svc.SetDone(e.ctx, farmer, bson.NewObjectID().Hex(), true); !errors.Is(err, ErrActivityNotFound) {
		t.Errorf("an unknown activity: %v", err)
	}
	// finished work from 3 years ago (outside the window for NEW activities) can still be corrected
	old, fid := bson.NewObjectID(), bson.NewObjectID()
	_, _ = e.db.Collection("farm_activities").InsertOne(e.ctx, bson.M{"_id": old, "farmer_id": fid, "kind": "other", "title": "x", "date": time.Now().AddDate(-3, 0, 0), "created_at": time.Now()})
	r := calReq()
	r.Date = time.Now().AddDate(-3, 0, 0).Format("2006-01-02")
	r.Title = "Fixed typo"
	if got, err := svc.Update(e.ctx, fid.Hex(), old.Hex(), r); err != nil || got.Title != "Fixed typo" {
		t.Errorf("editing an old activity: %+v %v", got, err)
	}
	if _, err := svc.Create(e.ctx, fid.Hex(), r); err == nil {
		t.Error("a NEW activity that old must still be refused")
	}
}

// A calendar keeps at most MaxFarmActivities.
func TestFarmCalendarHasACap(t *testing.T) {
	svc, e := calSvc(t)
	farmer := bson.NewObjectID()
	docs := make([]any, repository.MaxFarmActivities)
	for i := range docs {
		docs[i] = bson.M{"farmer_id": farmer, "kind": "other", "title": "x", "date": time.Now(), "created_at": time.Now()}
	}
	if _, err := e.db.Collection("farm_activities").InsertMany(e.ctx, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(e.ctx, farmer.Hex(), calReq()); !errors.Is(err, ErrActivityLimit) {
		t.Errorf("past the cap: %v", err)
	}
	if _, err := svc.Create(e.ctx, bson.NewObjectID().Hex(), calReq()); err != nil {
		t.Errorf("another farmer is not affected: %v", err)
	}
}
