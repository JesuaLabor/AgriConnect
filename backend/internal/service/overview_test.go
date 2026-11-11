package service

import (
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func newOverviewSvc(e *auditEnv) *OverviewService {
	return NewOverviewService(repository.NewOverviewRepository(e.db), e.tenants, e.users, repository.NewCropRequestRepository(e.db), e.price.priceRepo)
}

func (e *auditEnv) setUser(u *models.User, set bson.M) {
	e.t.Helper()
	if _, err := e.db.Collection("users").UpdateOne(e.ctx, bson.M{"_id": u.ID}, bson.M{"$set": set}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *auditEnv) setTenant(t *models.Tenant, set bson.M) {
	e.t.Helper()
	if _, err := e.db.Collection("tenants").UpdateOne(e.ctx, bson.M{"_id": t.ID}, bson.M{"$set": set}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *auditEnv) priceAt(crop *models.Crop, tenant *models.Tenant, created time.Time) {
	e.t.Helper()
	doc := bson.M{"crop_id": crop.ID, "crop_name": crop.Name, "unit": "kg", "price": 10.0, "region": region, "tenant_id": tenant.ID, "recorded_at": created, "created_at": created, "updated_at": created}
	if _, err := e.db.Collection("market_prices").InsertOne(e.ctx, doc); err != nil {
		e.t.Fatal(err)
	}
}

func TestOverviewIsPlatformAdminOnly(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	for _, u := range []*models.User{e.staffA, e.adminOf(e.tenantA, "ta@x.com"), e.farmerA, e.noRegion} {
		_, err := o.Overview(e.ctx, u.ID.Hex())
		e.wantForbidden(u.Email, err)
	}
	if _, err := o.Overview(e.ctx, "zzz"); err == nil {
		t.Error("bad id accepted")
	}
	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil || got.Tenants.Total != 2 {
		t.Fatalf("platform admin: %+v %v", got, err)
	}
}

func TestOverviewCounts(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	now := time.Now()
	o.now = func() time.Time { return now }

	// Tenants of every kind: A (active, has an admin who accepted), B (active, no admin yet), a trial ending in 3 days,
	// a trial that already ended (counts as suspended), a cancelled one, and a full one.
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	e.setUser(adminA, bson.M{"last_login_at": now.Add(-2 * 24 * time.Hour)})
	e.setUser(e.staffA, bson.M{"last_login_at": now.Add(-40 * 24 * time.Hour)}) // not active: too long ago
	e.setUser(e.staffA2, bson.M{"last_login_at": now.Add(-1 * time.Hour)})
	trial := e.mkTenant("Trial Town", "Trialville")
	end := now.Add(3 * 24 * time.Hour)
	e.setTenant(trial, bson.M{"status": models.TenantTrial, "trial_ends_at": end})
	ended := e.mkTenant("Ended Town", "Endedville")
	past := now.Add(-24 * time.Hour)
	e.setTenant(ended, bson.M{"status": models.TenantTrial, "trial_ends_at": past})
	cancelled := e.mkTenant("Cancelled Town", "Cancelledville")
	e.setTenant(cancelled, bson.M{"status": models.TenantCancelled})
	full := e.mkTenant("Full Town", "Fullville")
	e.setTenant(full, bson.M{"seat_limit": 1})
	e.place(e.mk("fullstaff@x.com", "Full", models.RoleLGUStaff, models.StatusApproved, region, province, "Fullville"), full, nil)

	// Members and queues.
	e.approve(e.farmerA)
	e.farmerB = e.approve(e.farmerB)
	buyer := e.mk("buyer@x.com", "Bea", models.RoleBuyer, models.StatusApproved, region, province, "Malaybalay")
	pending := e.mk("pending@x.com", "Pen", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
	// Weekly active members: signed in within 7 days AND approved. Farmer A (2 days) and farmer B (6 days) count; the buyer (10 days)
	// is too old, the pending farmer is not a member yet, and staff are not members (adminA signed in 2 days ago).
	e.setUser(e.farmerA, bson.M{"last_login_at": now.Add(-2 * 24 * time.Hour)})
	e.setUser(e.farmerB, bson.M{"last_login_at": now.Add(-6 * 24 * time.Hour)})
	e.setUser(buyer, bson.M{"last_login_at": now.Add(-10 * 24 * time.Hour)})
	e.setUser(pending, bson.M{"last_login_at": now.Add(-1 * time.Hour)})
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Okra"}); err != nil {
		t.Fatal(err)
	}

	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if got.Tenants.Total != 6 || got.Tenants.ByStatus[models.TenantActive] != 3 || got.Tenants.ByStatus[models.TenantTrial] != 1 ||
		got.Tenants.ByStatus[models.TenantSuspended] != 1 || got.Tenants.ByStatus[models.TenantCancelled] != 1 {
		t.Errorf("by status: %+v", got.Tenants)
	}
	if got.Tenants.TrialsEndingSoon != 1 {
		t.Errorf("trials ending soon = %d", got.Tenants.TrialsEndingSoon)
	}
	if got.Tenants.AtSeatLimit != 1 {
		t.Errorf("at seat limit = %d", got.Tenants.AtSeatLimit)
	}
	// Admin accepted only for A. B, trial, ended and full have none (cancelled tenants are not counted).
	if got.Tenants.NoAdminYet != 4 {
		t.Errorf("no admin yet = %d, want 4", got.Tenants.NoAdminYet)
	}
	if got.People.ActiveStaff != 2 { // adminA and staffA2 signed in within 30 days
		t.Errorf("active staff = %d", got.People.ActiveStaff)
	}
	if got.People.Members["farmer"] != 2 || got.People.Members["buyer"] != 1 || got.People.Members["supplier"] != 0 {
		t.Errorf("members: %+v", got.People.Members)
	}
	if got.People.ActiveMembers != 2 {
		t.Errorf("weekly active members = %d, want 2", got.People.ActiveMembers)
	}
	if got.People.NewMembers < 4 {
		t.Errorf("new members = %d", got.People.NewMembers)
	}
	if got.Queues.CropRequests != 1 || got.Queues.PendingApprovals != 1 {
		t.Errorf("queues: %+v", got.Queues)
	}
}

func TestOverviewPriceDaysUsePhilippineTime(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	corn := e.mkCrop("Corn")
	now := time.Now()
	o.now = func() time.Time { return now }
	pht := now.In(phtZone)
	midnight := time.Date(pht.Year(), pht.Month(), pht.Day(), 0, 0, 0, 0, phtZone)

	// 00:30 Philippine time today is still yesterday in UTC for part of the year's day: it belongs to today.
	e.priceAt(corn, e.tenantA, midnight.Add(30*time.Minute))
	e.priceAt(corn, e.tenantA, midnight.Add(-30*time.Minute))                 // 23:30 yesterday
	e.priceAt(corn, e.tenantB, midnight.AddDate(0, 0, -29).Add(time.Hour))    // the oldest day shown
	e.priceAt(corn, e.tenantB, midnight.AddDate(0, 0, -30).Add(23*time.Hour)) // one day too old
	hidden := midnight.Add(time.Hour)
	e.priceAt(corn, e.tenantB, hidden)
	if _, err := e.db.Collection("market_prices").UpdateOne(e.ctx, bson.M{"created_at": hidden}, bson.M{"$set": bson.M{"deleted_at": now}}); err != nil {
		t.Fatal(err)
	}

	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	days := got.Prices.PerDay
	if len(days) != 30 {
		t.Fatalf("%d days", len(days))
	}
	today, yesterday := midnight.Format("2006-01-02"), midnight.AddDate(0, 0, -1).Format("2006-01-02")
	oldest := midnight.AddDate(0, 0, -29).Format("2006-01-02")
	if days[29].Date != today || days[28].Date != yesterday || days[0].Date != oldest {
		t.Fatalf("days run %s .. %s, want %s .. %s", days[0].Date, days[29].Date, oldest, today)
	}
	if days[29].Count != 1 || days[28].Count != 1 || days[0].Count != 1 || got.Prices.Today != 1 {
		t.Errorf("counts: oldest %d yesterday %d today %d", days[0].Count, days[28].Count, days[29].Count)
	}
	if got.Prices.Total != 3 {
		t.Errorf("total = %d, want 3 (the 31st day and the hidden record do not count)", got.Prices.Total)
	}
}

func TestOverviewAdoptionTable(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	corn := e.mkCrop("Corn")
	now := time.Now()
	o.now = func() time.Time { return now }

	// A: recent price entries; B: only an old audit event; a third usable tenant with nothing (old); a brand-new one.
	e.priceAt(corn, e.tenantA, now.Add(-2*time.Hour))
	e.priceAt(corn, e.tenantA, now.Add(-3*24*time.Hour))
	e.priceAt(corn, e.tenantA, now.Add(-20*24*time.Hour)) // outside the 7-day count
	if _, err := e.db.Collection("audit_logs").InsertOne(e.ctx, bson.M{"ts": now.Add(-30 * 24 * time.Hour), "tenant_id": e.tenantB.ID, "action": "auth.login", "outcome": "success", "actor_name": "x", "actor_role": "lgu_staff"}); err != nil {
		t.Fatal(err)
	}
	idle := e.mkTenant("Idle Town", "Idleville")
	e.setTenant(idle, bson.M{"created_at": now.Add(-60 * 24 * time.Hour)})
	e.mkTenant("New Town", "Newville")                  // created just now, nothing yet: not quiet
	old := e.mkTenant("Old Suspended Town", "Oldville") // suspended long ago: its silence is expected, not "quiet"
	e.setTenant(old, bson.M{"status": models.TenantSuspended, "created_at": now.Add(-90 * 24 * time.Hour)})

	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]models.TenantAdoption{}
	for _, a := range got.Adoption {
		by[a.Name] = a
	}
	a := by[e.tenantA.Name]
	if a.Prices7d != 2 || a.Quiet || a.LastActivityAt == nil {
		t.Errorf("A: %+v", a)
	}
	if b := by[e.tenantB.Name]; !b.Quiet || b.Prices7d != 0 {
		t.Errorf("B (30 days quiet): %+v", b)
	}
	if i := by["Idle Town"]; !i.Quiet || i.LastActivityAt != nil {
		t.Errorf("idle: %+v", i)
	}
	if n := by["New Town"]; n.Quiet {
		t.Errorf("a new tenant is not quiet: %+v", n)
	}
	// Tenants that need attention come first; the most active one is last.
	if o := by["Old Suspended Town"]; o.Quiet {
		t.Errorf("a suspended tenant is not flagged quiet: %+v", o)
	}
	if len(got.Adoption) != 5 || got.Adoption[4].Name != e.tenantA.Name || !got.Adoption[0].Quiet {
		t.Errorf("order: %+v", got.Adoption)
	}
}

func TestOverviewEmptyPlatformAndCache(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil || got.Prices.Total != 0 || len(got.Prices.PerDay) != 30 || got.People.Members["farmer"] != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	e.mkTenant("Later Town", "Laterville")
	again, _ := o.Overview(e.ctx, e.super.ID.Hex())
	if again.Tenants.Total != 2 {
		t.Errorf("cache must serve the same snapshot within the minute, got %d tenants", again.Tenants.Total)
	}
	o.cache.Clear()
	if fresh, _ := o.Overview(e.ctx, e.super.ID.Hex()); fresh.Tenants.Total != 3 {
		t.Errorf("after the cache is cleared: %d tenants", fresh.Tenants.Total)
	}
}

func TestLoginTimeIsRecorded(t *testing.T) {
	e := newAuditEnv(t)
	u := e.mk("login@x.com", "Lou", models.RoleFarmer, models.StatusApproved, region, province, "Malaybalay")
	if u.LastLoginAt != nil {
		t.Fatal("login time before any login")
	}
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "login@x.com", Password: "wrong-password"}); err == nil {
		t.Fatal("wrong password accepted")
	}
	got, _ := e.users.FindByID(e.ctx, u.ID)
	if got.LastLoginAt != nil {
		t.Error("a failed login was recorded as a login")
	}
	before := time.Now().Add(-time.Second)
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "login@x.com", Password: "password1"}); err != nil {
		t.Fatal(err)
	}
	got, _ = e.users.FindByID(e.ctx, u.ID)
	if got.LastLoginAt == nil || got.LastLoginAt.Before(before) {
		t.Errorf("login time: %v", got.LastLoginAt)
	}
	if !got.UpdatedAt.Equal(u.UpdatedAt) {
		t.Error("a login must not change the profile's updated_at")
	}
}

// The marketplace tile counts new listings, orders and messages of the last 30 days, and only those.
func TestOverviewMarketActivity(t *testing.T) {
	e := newAuditEnv(t)
	o := newOverviewSvc(e)
	now := time.Now()
	o.now = func() time.Time { return now }
	add := func(coll string, age time.Duration, n int) {
		for i := 0; i < n; i++ {
			if _, err := e.db.Collection(coll).InsertOne(e.ctx, bson.M{"created_at": now.Add(-age), "note": "overview test"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	day := 24 * time.Hour
	add("produce_listings", 2*day, 2)
	add("produce_listings", 45*day, 1) // too old
	add("produce_transactions", 5*day, 1)
	add("produce_transactions", 31*day, 4) // too old
	add("supply_orders", day, 2)
	add("chat_messages", time.Hour, 3)
	add("chat_messages", 90*day, 5) // too old
	got, err := o.Overview(e.ctx, e.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	want := models.MarketOverview{Listings: 2, CropOrders: 1, SupplyOrders: 2, Messages: 3}
	if got.Market != want {
		t.Errorf("market = %+v, want %+v", got.Market, want)
	}
}
