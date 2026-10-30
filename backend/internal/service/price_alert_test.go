package service

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type alertEnv struct {
	*auditEnv
	svc    *PriceAlertService
	notifs *repository.NotificationRepository
	farmer *models.User
}

func newAlertEnv(t *testing.T) *alertEnv {
	t.Helper()
	e := newAuditEnv(t)
	notifs := repository.NewNotificationRepository(e.db)
	svc := NewPriceAlertService(repository.NewPriceWatchRepository(e.db), e.price.priceRepo, e.price.cropRepo, e.users, notifs)
	return &alertEnv{auditEnv: e, svc: svc, notifs: notifs, farmer: e.approve(e.farmerA)}
}

func (a *alertEnv) alerts(u *models.User) []models.Notification {
	a.t.Helper()
	l, err := a.notifs.ListUserNotifications(a.ctx, u.ID, 50)
	if err != nil {
		a.t.Fatal(err)
	}
	out := []models.Notification{}
	for _, n := range l {
		if n.Type == models.NotifTypePriceAlert {
			out = append(out, n)
		}
	}
	return out
}

func (a *alertEnv) follow(u *models.User, crop *models.Crop, pct int, dir string) *models.PriceWatchView {
	a.t.Helper()
	v, err := a.svc.Follow(a.ctx, u.ID.Hex(), models.CreatePriceWatchRequest{CropID: crop.ID.Hex(), ThresholdPct: pct, Direction: dir})
	if err != nil {
		a.t.Fatal(err)
	}
	return v
}

func (a *alertEnv) eval(crop *models.Crop) {
	a.t.Helper()
	if err := a.svc.Evaluate(a.ctx, crop.ID, "kg", regionCodeOf("", region)); err != nil {
		a.t.Fatal(err)
	}
}

func TestFollowRules(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	req := func(c *models.Crop) models.CreatePriceWatchRequest {
		return models.CreatePriceWatchRequest{CropID: c.ID.Hex()}
	}

	for _, u := range []*models.User{a.staffA, a.adminOf(a.tenantA, "ta@x.com"), a.super, a.farmerB /* still pending */} {
		_, err := a.svc.Follow(a.ctx, u.ID.Hex(), req(corn))
		a.wantForbidden(u.Email, err)
	}
	v, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), req(corn))
	if err != nil || v.Unit != "kg" || v.Region != "Region X - Northern Mindanao" || v.RegionCode != regionCodeOf("", region) || v.ThresholdPct != 10 || v.Direction != "any" || v.BaselinePrice != nil || v.CropName != "Corn" {
		t.Fatalf("defaults: %+v %v", v, err)
	}
	if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), req(corn)); !errors.Is(err, repository.ErrDuplicateWatch) {
		t.Errorf("duplicate follow: %v", err)
	}

	bad := map[string]models.CreatePriceWatchRequest{
		"no crop":      {},
		"unknown crop": {CropID: bson.NewObjectID().Hex()},
		"unit":         {CropID: corn.ID.Hex(), Unit: "ton"},
		"threshold":    {CropID: corn.ID.Hex(), Unit: "sack", ThresholdPct: 7},
		"direction":    {CropID: corn.ID.Hex(), Unit: "sack", Direction: "sideways"},
		"negative pct": {CropID: corn.ID.Hex(), Unit: "sack", ThresholdPct: -10},
	}
	for what, r := range bad {
		if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), r); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
	retired := a.mkCrop("Old crop")
	if _, err := a.crops.RetireCrop(a.ctx, a.super.ID.Hex(), retired.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), req(retired)); err == nil {
		t.Error("retired crop accepted")
	}
	// A person without a region must say which one.
	if _, err := a.db.Collection("users").UpdateOne(a.ctx, bson.M{"_id": a.farmer.ID}, bson.M{"$unset": bson.M{"region": "", "region_code": ""}}); err != nil {
		t.Fatal(err)
	}
	rice := a.mkCrop("Rice")
	if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), req(rice)); err == nil {
		t.Error("no region accepted")
	}
	if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), models.CreatePriceWatchRequest{CropID: rice.ID.Hex(), Region: "Region XI"}); err != nil {
		t.Errorf("explicit region: %v", err)
	}
}

func TestFollowLimitAndOwnership(t *testing.T) {
	a := newAlertEnv(t)
	var first *models.PriceWatchView
	for i := 0; i < models.MaxPriceWatchesPerUser; i++ {
		v := a.follow(a.farmer, a.mkCrop(fmt.Sprintf("Crop %c%c", 'a'+i, 'a'+i)), 0, "")
		if first == nil {
			first = v
		}
	}
	extra := a.mkCrop("One too many")
	if _, err := a.svc.Follow(a.ctx, a.farmer.ID.Hex(), models.CreatePriceWatchRequest{CropID: extra.ID.Hex()}); !errors.Is(err, ErrWatchLimit) {
		t.Errorf("21st follow: %v", err)
	}
	list, err := a.svc.List(a.ctx, a.farmer.ID.Hex())
	if err != nil || len(list) != models.MaxPriceWatchesPerUser {
		t.Fatalf("list: %d %v", len(list), err)
	}

	// Only the owner can change or remove a watch; everyone else gets "not found".
	other := a.approve(a.mk("fam2@x.com", "Fam", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	id := first.ID.Hex()
	pct := 20
	if err := a.svc.Update(a.ctx, other.ID.Hex(), id, models.UpdatePriceWatchRequest{ThresholdPct: &pct}); !errors.Is(err, repository.ErrWatchNotFound) {
		t.Errorf("update by another person: %v", err)
	}
	if err := a.svc.Unfollow(a.ctx, other.ID.Hex(), id); !errors.Is(err, repository.ErrWatchNotFound) {
		t.Errorf("unfollow by another person: %v", err)
	}
	if err := a.svc.Update(a.ctx, a.farmer.ID.Hex(), id, models.UpdatePriceWatchRequest{}); err == nil {
		t.Error("empty update accepted")
	}
	bad := 7
	if err := a.svc.Update(a.ctx, a.farmer.ID.Hex(), id, models.UpdatePriceWatchRequest{ThresholdPct: &bad}); err == nil {
		t.Error("bad threshold accepted")
	}
	down := "down"
	if err := a.svc.Update(a.ctx, a.farmer.ID.Hex(), id, models.UpdatePriceWatchRequest{ThresholdPct: &pct, Direction: &down}); err != nil {
		t.Fatal(err)
	}
	list, _ = a.svc.List(a.ctx, a.farmer.ID.Hex())
	found := false
	for _, w := range list {
		if w.ID == first.ID {
			found = w.ThresholdPct == 20 && w.Direction == "down"
		}
	}
	if !found {
		t.Error("update not stored")
	}
	if err := a.svc.Unfollow(a.ctx, a.farmer.ID.Hex(), id); err != nil {
		t.Fatal(err)
	}
	if err := a.svc.Unfollow(a.ctx, a.farmer.ID.Hex(), id); !errors.Is(err, repository.ErrWatchNotFound) {
		t.Errorf("second unfollow: %v", err)
	}
	if err := a.svc.Unfollow(a.ctx, a.farmer.ID.Hex(), "zzz"); !errors.Is(err, repository.ErrWatchNotFound) {
		t.Errorf("bad id: %v", err)
	}
}

func TestAlertFiresOnMoveAndResetsBaseline(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	a.seedPrices(corn, region, "kg", 2, 40, 42, 44) // the regional price is 42
	v := a.follow(a.farmer, corn, 10, "any")
	if v.BaselinePrice == nil || *v.BaselinePrice != 42 || v.CurrentPrice == nil || *v.CurrentPrice != 42 {
		t.Fatalf("baseline at follow: %+v", v)
	}
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 0 {
		t.Fatal("alert without a move")
	}
	a.seedPrices(corn, region, "kg", 0, 43) // +2.4%
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 0 {
		t.Fatal("alert below the threshold")
	}
	a.seedPrices(corn, region, "kg", 0, 50, 50) // today's median is 50: +19%
	a.eval(corn)
	got := a.alerts(a.farmer)
	if len(got) != 1 || got[0].Title != "Corn price up 19%" || !strings.Contains(got[0].Message, "₱42.00 to ₱50.00 per kg") || got[0].Link != "/market-prices?crop="+corn.ID.Hex() {
		t.Fatalf("alert: %+v", got)
	}
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 1 {
		t.Error("the same move alerted twice (baseline not reset)")
	}
	list, _ := a.svc.List(a.ctx, a.farmer.ID.Hex())
	if list[0].BaselinePrice == nil || *list[0].BaselinePrice != 50 || list[0].LastAlertAt == nil {
		t.Errorf("baseline after alert: %+v", list[0])
	}
}

func TestAlertCooldownDirectionAndBoundary(t *testing.T) {
	a := newAlertEnv(t)
	t0 := time.Now()
	a.svc.now = func() time.Time { return t0 }

	corn := a.mkCrop("Corn")
	a.seedPrices(corn, region, "kg", 3, 100)
	both := a.follow(a.farmer, corn, 10, "any")
	farmer2 := a.approve(a.mk("fam2@x.com", "Fam", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	upOnly := a.follow(farmer2, corn, 10, "up")
	farmer3 := a.approve(a.mk("fam3@x.com", "Fim", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	downOnly := a.follow(farmer3, corn, 10, "down")
	if both.BaselinePrice == nil || upOnly.BaselinePrice == nil || downOnly.BaselinePrice == nil {
		t.Fatal("baselines missing")
	}

	// Exactly +10% reaches the threshold; the "down" follower stays quiet.
	a.seedPrices(corn, region, "kg", 1, 110)
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 1 || len(a.alerts(farmer2)) != 1 || len(a.alerts(farmer3)) != 0 {
		t.Fatalf("at +10%%: any=%d up=%d down=%d", len(a.alerts(a.farmer)), len(a.alerts(farmer2)), len(a.alerts(farmer3)))
	}
	// Just under the threshold from the new baseline of 110: 99.1 is -9.9%.
	a.seedPrices(corn, region, "kg", 0, 99.1)
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 1 {
		t.Error("alert just under the threshold")
	}
	// A big drop right after an alert is held back by the cooldown, then fires once the day has passed.
	a.seedPrices(corn, region, "kg", 0, 60, 60, 60, 60) // median now 60
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 1 || len(a.alerts(farmer3)) != 1 {
		// farmer3 (down only) had no alert before, so the cooldown does not apply to them
		t.Fatalf("cooldown: any=%d down=%d", len(a.alerts(a.farmer)), len(a.alerts(farmer3)))
	}
	if len(a.alerts(farmer2)) != 1 {
		t.Error("an up-only follower was told about a drop")
	}
	a.svc.now = func() time.Time { return t0.Add(25 * time.Hour) }
	a.eval(corn)
	got := a.alerts(a.farmer)
	if len(got) != 2 || !strings.Contains(got[0].Title, "down") {
		t.Errorf("after the cooldown: %+v", got)
	}
}

func TestAlertEvidenceRules(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	a.seedPrices(corn, region, "kg", 2, 50)
	a.follow(a.farmer, corn, 10, "any")

	// Another region, another unit and hidden records never move the price.
	a.seedPrices(corn, "Region Y", "kg", 0, 500)
	a.seedPrices(corn, region, "sack", 0, 500)
	a.seedPrices(corn, region, "kg", 0, 500)
	if _, err := a.db.Collection("market_prices").UpdateMany(a.ctx, bson.M{"price": 500, "region": region, "unit": "kg"}, bson.M{"$set": bson.M{"deleted_at": time.Now()}}); err != nil {
		t.Fatal(err)
	}
	// An outlier the recorder confirmed is ignored too.
	if _, err := a.db.Collection("market_prices").InsertOne(a.ctx, bson.M{"crop_id": corn.ID, "crop_name": "Corn", "unit": "kg", "price": 900.0, "region": region, "region_code": regionCodeOf("", region), "outlier_confirmed": true,
		"recorded_at": time.Now().UTC().Truncate(24 * time.Hour), "created_at": time.Now(), "updated_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 0 {
		t.Fatalf("alert from data that must not count: %+v", a.alerts(a.farmer))
	}
	cur, _ := a.svc.currentPrice(a.ctx, corn.ID, "kg", regionCodeOf("", region))
	if cur == nil || *cur != 50 {
		t.Errorf("current price = %v", cur)
	}
}

func TestAlertBaselineFromFirstData(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	if v := a.follow(a.farmer, corn, 5, "any"); v.BaselinePrice != nil {
		t.Fatal("baseline invented without data")
	}
	a.eval(corn) // no data at all: nothing happens
	a.seedPrices(corn, region, "kg", 1, 30)
	a.eval(corn)
	if n := len(a.alerts(a.farmer)); n != 0 {
		t.Fatalf("the first price alerted (%d)", n)
	}
	list, _ := a.svc.List(a.ctx, a.farmer.ID.Hex())
	if list[0].BaselinePrice == nil || *list[0].BaselinePrice != 30 {
		t.Fatalf("baseline not set from the first data: %+v", list[0])
	}
	a.seedPrices(corn, region, "kg", 0, 33) // +10% against the new baseline
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 1 {
		t.Error("no alert after the first baseline")
	}
}

func TestAlertSkipsPeopleWhoAreNoLongerApproved(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	a.seedPrices(corn, region, "kg", 2, 40)
	a.follow(a.farmer, corn, 10, "any")
	if _, err := a.db.Collection("users").UpdateOne(a.ctx, bson.M{"_id": a.farmer.ID}, bson.M{"$set": bson.M{"status": models.StatusSuspended}}); err != nil {
		t.Fatal(err)
	}
	a.seedPrices(corn, region, "kg", 0, 60)
	a.eval(corn)
	if len(a.alerts(a.farmer)) != 0 {
		t.Error("a suspended person was notified")
	}
	if _, err := a.db.Collection("users").UpdateOne(a.ctx, bson.M{"_id": a.farmer.ID}, bson.M{"$set": bson.M{"status": models.StatusApproved}}); err != nil {
		t.Fatal(err)
	}
	a.eval(corn) // the move was never reported, so a reinstated person still hears about it
	if len(a.alerts(a.farmer)) != 1 {
		t.Error("alert lost for a reinstated person")
	}
}

func TestConcurrentEvaluationsSendOneAlert(t *testing.T) {
	a := newAlertEnv(t)
	corn := a.mkCrop("Corn")
	a.seedPrices(corn, region, "kg", 2, 40)
	a.follow(a.farmer, corn, 10, "any")
	a.seedPrices(corn, region, "kg", 0, 80)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = a.svc.Evaluate(a.ctx, corn.ID, "kg", regionCodeOf("", region))
		}()
	}
	wg.Wait()
	if n := len(a.alerts(a.farmer)); n != 1 {
		t.Fatalf("%d alerts from 8 simultaneous evaluations, want exactly 1", n)
	}
}

func TestSavingPricesTriggersAlerts(t *testing.T) {
	a := newAlertEnv(t)
	a.price.SetAlerts(a.svc)
	corn, rice := a.mkCrop("Corn"), a.mkCrop("Rice")
	a.seedPrices(corn, region, "kg", 2, 40)
	a.seedPrices(rice, region, "kg", 2, 40)
	a.follow(a.farmer, corn, 10, "any")
	f2 := a.approve(a.mk("fam2@x.com", "Fam", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	a.follow(f2, rice, 10, "any")

	waitFor := func(u *models.User, want int) {
		t.Helper()
		for i := 0; i < 60; i++ {
			if len(a.alerts(u)) == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s has %d alerts, want %d", u.Email, len(a.alerts(u)), want)
	}
	// A single recorded price (the request returns without waiting for the alert).
	a.record(a.staffA, corn, 60)
	waitFor(a.farmer, 1)
	// A bulk survey evaluates each crop.
	res, err := a.price.CreatePriceRecordsBulk(a.ctx, a.staffA.ID.Hex(), models.BulkPriceRequest{MarketLocation: "Bulk Market", Items: []models.BulkPriceItem{{CropID: rice.ID.Hex(), Unit: "kg", Price: 70, ConfirmOutlier: true}}})
	if err != nil || res[0].Status != models.BulkSaved {
		t.Fatal(res, err)
	}
	waitFor(f2, 1)
	// An edit that moves the price alerts too (after the day's cooldown for corn, so check rice's follower stays at one).
	time.Sleep(200 * time.Millisecond)
	if len(a.alerts(f2)) != 1 {
		t.Errorf("extra alerts for rice: %d", len(a.alerts(f2)))
	}
}
