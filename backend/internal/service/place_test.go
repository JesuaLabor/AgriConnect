package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const bukidnon = "1001300000"

// cityCode finds a city or municipality by its PSGC name inside a province.
func cityCode(t *testing.T, province, name string) (code string, firstBarangay *psgc.Place) {
	t.Helper()
	ix := psgc.MustDefault()
	for _, c := range ix.Children(province) {
		if c.Name == name {
			kids := ix.Children(c.Code)
			return c.Code, kids[0]
		}
	}
	t.Fatalf("%s not found", name)
	return "", nil
}

func newPlaceSvc(e *auditEnv) *PlaceService {
	return NewPlaceService(repository.NewPlaceRepository(e.db), e.users, e.audit)
}

func (e *auditEnv) mkTenantByCode(name, code string) *models.Tenant {
	e.t.Helper()
	res, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: name, LocationCode: code, Status: models.TenantActive})
	if err != nil {
		e.t.Fatal(err)
	}
	return &res.Tenant.Tenant
}

func TestTenantFromPSGCCode(t *testing.T) {
	e := newAuditEnv(t)
	valencia, brgy := cityCode(t, bukidnon, "City of Valencia")
	tn := e.mkTenantByCode("Valencia City LGU", valencia)
	if tn.Municipality != "City of Valencia" || tn.Province != "Bukidnon" || tn.Region != "Region X - Northern Mindanao" || tn.MunicipalityCode != valencia || tn.RegionCode != "1000000000" || tn.ProvinceCode != bukidnon {
		t.Errorf("tenant place: %+v", tn)
	}
	_ = brgy
	// The same place under another spelling, typed by hand, is the same city: refused.
	_, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Other", Region: "Region X - Northern Mindanao", Province: "Bukidnon", Municipality: "Valencia City"})
	if !errors.Is(err, repository.ErrDuplicateTenant) {
		t.Errorf("same city twice: %v", err)
	}
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Region only", LocationCode: "1000000000"}); err == nil {
		t.Error("a region is not a municipality")
	}
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Bad", LocationCode: "9999999999"}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("unknown code: %v", err)
	}
	// Names that match nothing still create a tenant by name (older clients), without a code.
	odd, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Odd", Region: "Region X", Province: "Bukidnon", Municipality: "Atlantis"})
	if err != nil || odd.Tenant.MunicipalityCode != "" {
		t.Errorf("unmatched names: %+v %v", odd, err)
	}
}

func TestRegisterByPSGCCodeFindsTheTenantWhateverItsSpelling(t *testing.T) {
	e := newAuditEnv(t)
	valencia, brgy := cityCode(t, bukidnon, "City of Valencia")
	tn := e.mkTenantByCode("Valencia LGU", valencia)
	// Only the code can find this tenant: its name key and its stored names no longer look like the user's.
	if _, err := e.db.Collection("tenants").UpdateOne(e.ctx, bson.M{"_id": tn.ID}, bson.M{"$set": bson.M{"key": "other|key|entirely", "municipality": "Valencia City (old spelling)"}}); err != nil {
		t.Fatal(err)
	}
	res, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "farmer@x.com", Password: "password1", Role: models.RoleFarmer, FirstName: "Fay", LastName: "F", LocationCode: brgy.Code,
		Region: "ignored", Municipality: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	u := res.User
	if u.TenantID != tn.ID || u.Municipality != "City of Valencia" || u.Barangay != brgy.Name || u.BarangayCode != brgy.Code || u.MunicipalityCode != valencia || u.Region != "Region X - Northern Mindanao" {
		t.Errorf("registered user: %+v", u)
	}
	if _, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "bad@x.com", Password: "password1", Role: models.RoleFarmer, FirstName: "B", LastName: "B", LocationCode: "123"}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("bad code: %v", err)
	}
	// Names only still work (older clients) and still find a tenant by name.
	legacy, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "old@x.com", Password: "password1", Role: models.RoleFarmer, FirstName: "O", LastName: "O",
		Region: e.tenantA.Region, Province: e.tenantA.Province, Municipality: e.tenantA.Municipality})
	if err != nil || legacy.User.TenantID != e.tenantA.ID || legacy.User.MunicipalityCode != "" {
		t.Errorf("names only: %+v %v", legacy, err)
	}
}

func TestProfileLocationByCodeAndStaleCodes(t *testing.T) {
	e := newAuditEnv(t)
	valencia, brgy := cityCode(t, bukidnon, "City of Valencia")
	u := e.mk("p@x.com", "Pia", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
	code := brgy.Code
	got, err := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{LocationCode: &code})
	if err != nil || got.MunicipalityCode != valencia || got.Barangay != brgy.Name || got.Region != "Region X - Northern Mindanao" {
		t.Fatalf("by code: %+v %v", got, err)
	}
	// Changing a name by hand makes the code stale, so the codes are cleared rather than left disagreeing.
	muni := "Somewhere Else"
	got, err = e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{Municipality: &muni})
	if err != nil || got.Municipality != muni || got.MunicipalityCode != "" || got.RegionCode != "" {
		t.Errorf("names only: %+v %v", got, err)
	}
	bad := "nope"
	if _, err := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{LocationCode: &bad}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("bad code: %v", err)
	}
	// An approved account's place stays locked, codes included.
	approved := e.approve(u)
	again, _ := cityCode(t, bukidnon, "Impasug-ong")
	if _, err := e.usrs.UpdateProfile(e.ctx, approved.ID.Hex(), models.UpdateProfileRequest{LocationCode: &again}); err != nil {
		t.Fatal(err)
	}
	if now, _ := e.users.FindByID(e.ctx, u.ID); now.Municipality != muni {
		t.Errorf("an approved account's place changed: %q", now.Municipality)
	}
}

// legacy records, as they are in the database before the PSGC was adopted
func (e *auditEnv) legacyUser(email, reg, prov, muni, brgy string) bson.ObjectID {
	e.t.Helper()
	res, err := e.db.Collection("users").InsertOne(e.ctx, bson.M{"email": email, "role": "farmer", "status": "approved", "first_name": "L", "last_name": "L",
		"region": reg, "province": prov, "municipality": muni, "barangay": brgy, "created_at": time.Now(), "updated_at": time.Now()})
	if err != nil {
		e.t.Fatal(err)
	}
	return res.InsertedID.(bson.ObjectID)
}

func TestMigratePlaces(t *testing.T) {
	e := newAuditEnv(t)
	svc := newPlaceSvc(e)
	_, brgy := cityCode(t, bukidnon, "City of Valencia")
	ix := psgc.MustDefault()

	farmer := e.legacyUser("f1@x.com", "Region X - Northern Mindanao", "Bukidnon", "Valencia City", strings.ToUpper(brgy.Name))
	ncr := e.legacyUser("f2@x.com", "NCR - National Capital Region", "Metro Manila", "Quezon City", "")
	moved := e.legacyUser("f3@x.com", "Region VI - Western Visayas", "Negros Occidental", "Bacolod City", "")
	unknown := e.legacyUser("f4@x.com", "Region X - Northern Mindanao", "Bukidnon", "Atlantis", "Poblacion")
	regionOnly := e.legacyUser("f5@x.com", "Region XI - Davao Region", "", "", "")
	prog, err := e.db.Collection("programs").InsertOne(e.ctx, bson.M{"title": "P", "region": "Region X - Northern Mindanao", "province": "Bukidnon", "municipality": "Impasugong", "status": "open", "created_at": time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	e.price.priceRepo.Create(e.ctx, &models.MarketPrice{CropName: "x", Region: "Region X - Northern Mindanao", Unit: "kg", Price: 1})
	if _, err := e.db.Collection("price_watches").InsertOne(e.ctx, bson.M{"user_id": farmer, "crop_id": bson.NewObjectID(), "unit": "kg", "region": "Region XIII - Caraga", "threshold_pct": 10, "direction": "any", "created_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	// Tenants: one matches, one is the same city under another spelling, one is unknown.
	if _, err := e.db.Collection("tenants").UpdateOne(e.ctx, bson.M{"_id": e.tenantA.ID}, bson.M{"$set": bson.M{"region": "Region X - Northern Mindanao", "province": "Bukidnon", "municipality": "Valencia City"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Collection("tenants").UpdateOne(e.ctx, bson.M{"_id": e.tenantB.ID}, bson.M{"$set": bson.M{"region": "Region X - Northern Mindanao", "province": "Bukidnon", "municipality": "City of Valencia", "key": "x|y|dup"}}); err != nil {
		t.Fatal(err)
	}

	rep, err := svc.MigratePlaces(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	get := func(id bson.ObjectID) models.User { u, _ := e.users.FindByID(e.ctx, id); return *u }

	f := get(farmer)
	if f.Municipality != "City of Valencia" || f.MunicipalityCode == "" || f.Barangay != brgy.Name || f.BarangayCode != brgy.Code || f.ProvinceCode != bukidnon || f.PlaceLegacy == nil ||
		f.PlaceLegacy.Municipality != "Valencia City" || f.PlaceLegacy.Barangay != strings.ToUpper(brgy.Name) {
		t.Errorf("farmer: %+v legacy %+v", f, f.PlaceLegacy)
	}
	n := get(ncr)
	if n.Municipality != "Quezon City" || n.Province != "" || n.ProvinceCode != "" || n.RegionCode != "1300000000" || n.PlaceLegacy.Province != "Metro Manila" {
		t.Errorf("ncr: %+v", n)
	}
	m := get(moved)
	if m.RegionCode != "1800000000" || m.Region != "NIR - Negros Island Region" || m.Province != "" || m.PlaceLegacy.Province != "Negros Occidental" || m.MunicipalityCode == "" {
		t.Errorf("province now in another region: %+v", m)
	}
	u := get(unknown)
	if u.MunicipalityCode != "" || u.Municipality != "Atlantis" || u.Barangay != "Poblacion" || u.RegionCode != "1000000000" || u.ProvinceCode != bukidnon {
		t.Errorf("unknown place must keep its text and get the codes that did match: %+v", u)
	}
	if r := get(regionOnly); r.RegionCode != "1100000000" || r.Region != "Region XI - Davao Region" {
		t.Errorf("region only: %+v", r)
	}
	var p models.Program
	_ = e.db.Collection("programs").FindOne(e.ctx, bson.M{"_id": prog.InsertedID}).Decode(&p)
	if p.Municipality != "Impasug-ong" || p.MunicipalityCode == "" || p.RegionCode != "1000000000" {
		t.Errorf("program: %+v", p)
	}
	if n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{"region_code": "1000000000"}); n != 1 {
		t.Error("price region code not set")
	}
	if n, _ := e.db.Collection("price_watches").CountDocuments(e.ctx, bson.M{"region_code": "1600000000"}); n != 1 {
		t.Error("price alert region code not set")
	}
	// Tenant A got the code; tenant B (same city, other spelling) conflicts and is left for the Platform Admin.
	ta, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
	tb, _ := e.tenants.FindByID(e.ctx, e.tenantB.ID)
	if ta.MunicipalityCode == "" || ta.Municipality != "City of Valencia" || ta.PlaceLegacy == nil || ta.PlaceLegacy.Municipality != "Valencia City" || ta.Key != e.tenantA.Key {
		t.Errorf("tenant A: %+v (its key must not change)", ta)
	}
	if tb.MunicipalityCode != "" || rep.TenantConflicts != 1 {
		t.Errorf("tenant B: %+v conflicts %d", tb, rep.TenantConflicts)
	}
	_ = ix

	// Idempotent: nothing more to do, nothing changes.
	rep2, err := svc.MigratePlaces(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Matched["users"] != 0 || rep2.Matched["tenants"] != 0 || rep2.Matched["programs"] != 0 {
		t.Errorf("second run changed records: %+v", rep2)
	}
	if again := get(farmer); again.PlaceLegacy.Municipality != "Valencia City" {
		t.Error("the original names must be kept through repeated runs")
	}
}

func TestMigratedTenantKeepsItsOldAuditEntries(t *testing.T) {
	e := newAuditEnv(t)
	// an entry written before tenants existed carries only the names the place had then
	if _, err := e.db.Collection("audit_logs").InsertOne(e.ctx, bson.M{"ts": time.Now().Add(-time.Hour), "actor_name": "old", "actor_role": "lgu_staff", "action": "program.create",
		"outcome": "success", "target_label": "legacy-entry", "region": "Region X - Northern Mindanao", "province": "Bukidnon", "municipality": "Valencia City"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Collection("tenants").UpdateOne(e.ctx, bson.M{"_id": e.tenantA.ID}, bson.M{"$set": bson.M{"region": "Region X - Northern Mindanao", "province": "Bukidnon", "municipality": "Valencia City"}}); err != nil {
		t.Fatal(err)
	}
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	if got := e.list(adminA, models.AuditQuery{}); !containsLabel(got, "legacy-entry") {
		t.Fatal("setup: the legacy entry is not visible before the migration")
	}
	if _, err := newPlaceSvc(e).MigratePlaces(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.list(adminA, models.AuditQuery{}); !containsLabel(got, "legacy-entry") {
		t.Error("the tenant lost its pre-tenant audit entries after its place was renamed to the official name")
	}
	if got := e.list(e.adminOf(e.tenantB, "tb@x.com"), models.AuditQuery{}); containsLabel(got, "legacy-entry") {
		t.Error("another tenant sees the entry")
	}
}

func containsLabel(items []models.AuditEntry, label string) bool {
	for _, i := range items {
		if i.TargetLabel == label {
			return true
		}
	}
	return false
}

func TestUnmatchedPlacesAndAssign(t *testing.T) {
	e := newAuditEnv(t)
	svc := newPlaceSvc(e)
	a := e.legacyUser("a@x.com", "Region X - Northern Mindanao", "Bukidnon", "Atlantis", "Poblacion")
	e.legacyUser("b@x.com", "Region X - Northern Mindanao", "Bukidnon", "Atlantis", "Centro")
	e.legacyUser("c@x.com", "Region X - Northern Mindanao", "Bukidnon", "Lemuria", "")
	if _, err := svc.MigratePlaces(e.ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []*models.User{e.staffA, e.farmerA, e.noRegion} {
		_, err := svc.ListUnmatched(e.ctx, u.ID.Hex())
		e.wantForbidden(u.Email, err)
		_, err = svc.AssignPlace(e.ctx, u.ID.Hex(), models.AssignPlaceRequest{})
		e.wantForbidden(u.Email+" assign", err)
	}
	list, err := svc.ListUnmatched(e.ctx, e.super.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, p := range list {
		counts[p.Municipality] += p.Users
	}
	if counts["Atlantis"] != 2 || counts["Lemuria"] != 1 {
		t.Errorf("unmatched: %+v", list)
	}

	code, _ := cityCode(t, bukidnon, "Impasug-ong")
	req := models.AssignPlaceRequest{Region: "Region X - Northern Mindanao", Province: "Bukidnon", Municipality: "Atlantis", LocationCode: code}
	if _, err := svc.AssignPlace(e.ctx, e.super.ID.Hex(), models.AssignPlaceRequest{Region: req.Region, Province: req.Province, Municipality: req.Municipality, LocationCode: "1000000000"}); err == nil {
		t.Error("a region is not enough")
	}
	if _, err := svc.AssignPlace(e.ctx, e.super.ID.Hex(), models.AssignPlaceRequest{Region: req.Region, LocationCode: code}); err == nil {
		t.Error("missing municipality accepted")
	}
	n, err := svc.AssignPlace(e.ctx, e.super.ID.Hex(), req)
	if err != nil || n != 2 {
		t.Fatalf("assign: %d %v", n, err)
	}
	u, _ := e.users.FindByID(e.ctx, a)
	if u.Municipality != "Impasug-ong" || u.MunicipalityCode != code || u.Barangay != "Poblacion" || u.BarangayCode != "" || u.PlaceLegacy.Municipality != "Atlantis" {
		t.Errorf("assigned user: %+v", u)
	}
	if left, _ := svc.ListUnmatched(e.ctx, e.super.ID.Hex()); len(left) != 1 || left[0].Municipality != "Lemuria" {
		t.Errorf("still unmatched: %+v", left)
	}
	if got := e.list(e.super, models.AuditQuery{Action: models.AuditPlaceAssign}); len(got) != 1 || !strings.Contains(got[0].Note, "Atlantis") {
		t.Errorf("audit: %+v", got)
	}
}

func TestPriceAndAlertCarryTheRegionCode(t *testing.T) {
	e := newAuditEnv(t)
	valencia, _ := cityCode(t, bukidnon, "City of Valencia")
	tn := e.mkTenantByCode("Valencia LGU", valencia)
	staff := e.place(e.mk("s@x.com", "Sam", models.RoleLGUStaff, models.StatusApproved, tn.Region, tn.Province, tn.Municipality), tn, models.PermissionPresets["full"])
	e.setUser(staff, bson.M{"region_code": tn.RegionCode})
	corn := e.mkCrop("Corn")
	p, err := e.price.CreatePriceRecord(e.ctx, staff.ID.Hex(), models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, Unit: "kg", MarketLocation: "M"})
	if err != nil || p.RegionCode != "1000000000" || p.Region != "Region X - Northern Mindanao" {
		t.Errorf("price: %+v %v", p, err)
	}
}
