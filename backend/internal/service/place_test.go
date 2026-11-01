package service

import (
	"errors"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const bukidnon = "1001300000"

// cityCode finds a city or municipality by its PSGC name inside a province and returns its code and its first barangay.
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
	impasugong, _ := cityCode(t, bukidnon, "Impasug-ong")
	tn := e.mkTenantByCode("Impasug-ong LGU", impasugong)
	if tn.Municipality != "Impasug-ong" || tn.Province != "Bukidnon" || tn.Region != "Region X - Northern Mindanao" || tn.MunicipalityCode != impasugong || tn.RegionCode != "1000000000" || tn.ProvinceCode != bukidnon {
		t.Errorf("tenant place: %+v", tn)
	}
	// One tenant per city or municipality code.
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Other", LocationCode: impasugong}); !errors.Is(err, repository.ErrDuplicateTenant) {
		t.Errorf("same city twice: %v", err)
	}
	// A place is only ever chosen from the list: a region, an unknown code, or names alone are refused.
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Region only", LocationCode: "1000000000"}); err == nil {
		t.Error("a region is not a municipality")
	}
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Bad", LocationCode: "9999999999"}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("unknown code: %v", err)
	}
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), models.CreateTenantRequest{Name: "Names", LocationCode: ""}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("no place: %v", err)
	}
}

func TestRegisterByPSGCCodeFindsTheTenant(t *testing.T) {
	e := newAuditEnv(t)
	impasugong, brgy := cityCode(t, bukidnon, "Impasug-ong")
	tn := e.mkTenantByCode("Impasug-ong LGU", impasugong)
	res, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "farmer@x.com", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "Fay", LastName: "F", LocationCode: brgy.Code,
		Region: "ignored", Municipality: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	u := res.User
	if u.TenantID != tn.ID || u.Municipality != "Impasug-ong" || u.Barangay != brgy.Name || u.BarangayCode != brgy.Code || u.MunicipalityCode != impasugong || u.Region != "Region X - Northern Mindanao" {
		t.Errorf("registered user: %+v", u)
	}
	// Names alone are not a place.
	if _, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "old@x.com", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "O", LastName: "O",
		Region: e.tenantA.Region, Province: e.tenantA.Province, Municipality: e.tenantA.Municipality}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("names only: %v", err)
	}
	if _, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "bad@x.com", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "B", LastName: "B", LocationCode: "123"}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("bad code: %v", err)
	}
	// A place with no tenant still registers; the account waits for the Platform Admin.
	other, _ := cityCode(t, bukidnon, "Manolo Fortich")
	res, err = e.auth.Register(e.ctx, models.RegisterRequest{Email: "free@x.com", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "F", LastName: "F", LocationCode: other})
	if err != nil || !res.User.TenantID.IsZero() || res.User.MunicipalityCode != other {
		t.Errorf("place without a tenant: %+v %v", res, err)
	}
}

func TestProfilePlaceChangesOnlyByCode(t *testing.T) {
	e := newAuditEnv(t)
	impasugong, brgy := cityCode(t, bukidnon, "Impasug-ong")
	tn := e.mkTenantByCode("Impasug-ong LGU", impasugong)
	u := e.mk("p@x.com", "Pia", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
	code := brgy.Code
	got, err := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{LocationCode: &code})
	if err != nil || got.MunicipalityCode != impasugong || got.Barangay != brgy.Name || got.Region != "Region X - Northern Mindanao" || got.TenantID != tn.ID {
		t.Fatalf("by code: %+v %v", got, err)
	}
	// Free-text place fields are ignored: the place and its codes stay as chosen.
	muni := "Somewhere Else"
	got, err = e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{Municipality: &muni})
	if err != nil || got.Municipality != "Impasug-ong" || got.MunicipalityCode != impasugong {
		t.Errorf("names only: %+v %v", got, err)
	}
	bad := "nope"
	if _, err := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{LocationCode: &bad}); !errors.Is(err, ErrBadLocation) {
		t.Errorf("bad code: %v", err)
	}
	// An approved account's place stays locked, codes included.
	approved := e.approve(u)
	again, _ := cityCode(t, bukidnon, "Manolo Fortich")
	if _, err := e.usrs.UpdateProfile(e.ctx, approved.ID.Hex(), models.UpdateProfileRequest{LocationCode: &again}); err != nil {
		t.Fatal(err)
	}
	if now, _ := e.users.FindByID(e.ctx, u.ID); now.MunicipalityCode != impasugong {
		t.Errorf("an approved account's place changed: %q", now.MunicipalityCode)
	}
}

func TestPriceAndAlertCarryTheRegionCode(t *testing.T) {
	e := newAuditEnv(t)
	impasugong, _ := cityCode(t, bukidnon, "Impasug-ong")
	tn := e.mkTenantByCode("Impasug-ong LGU", impasugong)
	staff := e.place(e.mk("s@x.com", "Sam", models.RoleLGUStaff, models.StatusApproved, tn.Region, tn.Province, tn.Municipality), tn, models.PermissionPresets["full"])
	corn := e.mkCrop("Corn")
	p, err := e.price.CreatePriceRecord(e.ctx, staff.ID.Hex(), models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, Unit: "kg", MarketLocation: "M"})
	if err != nil || p.RegionCode != "1000000000" || p.Region != "Region X - Northern Mindanao" {
		t.Errorf("price: %+v %v", p, err)
	}
	// A recorder without a place chosen from the list cannot record (the price would have no region).
	nobody := e.place(e.mk("n@x.com", "Nia", models.RoleLGUStaff, models.StatusApproved, "Somewhere", "", ""), e.tenantA, models.PermissionPresets["full"])
	e.setUser(nobody, bson.M{"region_code": ""})
	if _, err := e.price.CreatePriceRecord(e.ctx, nobody.ID.Hex(), models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, Unit: "kg", MarketLocation: "M"}); err == nil {
		t.Error("a recorder without a region code recorded a price")
	}
}

// Region filters used to be unanchored regular expressions on the name, so "Region X" also matched "Region XI".
func TestPriceFiltersAreByRegionCode(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	e.seedPrices(corn, "Region X - Northern Mindanao", "kg", 1, 20)
	e.seedPrices(corn, "Region XI - Davao Region", "kg", 1, 99)
	xi := psgc.MustDefault().Match("Region XI", "", "", "").RegionCode
	if xi == "" {
		t.Fatal("Region XI not found")
	}
	for name, q := range map[string]PriceQuery{"by name": {Region: "Region X"}, "by code": {RegionCode: "1000000000"}} {
		got, err := e.price.ListPriceHistory(e.ctx, q)
		if err != nil || len(got) != 1 || got[0].Price != 20 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if got, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{RegionCode: xi}); len(got) != 1 || got[0].Price != 99 {
		t.Errorf("Region XI: %+v", got)
	}
	// A region that does not exist matches nothing (not everything).
	if got, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{Region: "Atlantis"}); len(got) != 0 {
		t.Errorf("unknown region: %+v", got)
	}
	if got, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{}); len(got) != 2 {
		t.Errorf("no filter: %d", len(got))
	}
	latest, err := e.price.GetLatestPrice(e.ctx, PriceQuery{CropID: corn.ID.Hex(), RegionCode: xi})
	if err != nil || latest.Price != 99 {
		t.Errorf("latest in Region XI: %+v %v", latest, err)
	}
}

func TestProgramsAreListedAndAppliedToByPlaceCode(t *testing.T) {
	e := newAuditEnv(t)
	impasugong, _ := cityCode(t, bukidnon, "Impasug-ong")
	manolo, _ := cityCode(t, bukidnon, "Manolo Fortich")
	mk := func(title, code string) *models.Program {
		p, err := e.prog.CreateProgram(e.ctx, e.super.ID.Hex(), models.CreateProgramRequest{Title: title, Description: "d", LocationCode: code})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	mk("Impasug-ong only", impasugong)
	mk("Manolo only", manolo)
	all, err := e.prog.CreateProgram(e.ctx, e.super.ID.Hex(), models.CreateProgramRequest{Title: "Everyone", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}
	titles := func(list []models.Program, err error) map[string]bool {
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, p := range list {
			m[p.Title] = true
		}
		return m
	}
	if got := titles(e.prog.ListPrograms(e.ctx, "", impasugong, false)); !got["Impasug-ong only"] || got["Manolo only"] || !got["Everyone"] {
		t.Errorf("with open programs: %v", got)
	}
	if got := titles(e.prog.ListPrograms(e.ctx, "", impasugong, true)); !got["Impasug-ong only"] || got["Everyone"] || len(got) != 1 {
		t.Errorf("exact: %v", got)
	}
	if got := titles(e.prog.ListPrograms(e.ctx, "", "", false)); len(got) != 3 {
		t.Errorf("no filter: %v", got)
	}
	if got := titles(e.prog.ListPrograms(e.ctx, "", "9999999999", false)); got["Impasug-ong only"] || got["Manolo only"] {
		t.Errorf("unknown code must not match everything: %v", got)
	}

	// Eligibility compares codes, not spellings.
	local := e.approve(e.mk("local@x.com", "Lia", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"))
	e.setUser(local, bson.M{"municipality": "Impasug-ong", "municipality_code": impasugong, "region_code": "1000000000"})
	local, _ = e.users.FindByID(e.ctx, local.ID)
	req := models.SubmitApplicationRequest{FarmSizeHectares: 1, CropsGrown: []string{"rice"}}
	if _, err := e.prog.SubmitApplication(e.ctx, local.ID.Hex(), all.ID.Hex(), req); err != nil {
		t.Errorf("open program: %v", err)
	}
	progs, _ := e.prog.ListPrograms(e.ctx, "", impasugong, true)
	if _, err := e.prog.SubmitApplication(e.ctx, local.ID.Hex(), progs[0].ID.Hex(), req); err != nil {
		t.Errorf("own municipality's program: %v", err)
	}
	other, _ := e.prog.ListPrograms(e.ctx, "", manolo, true)
	if _, err := e.prog.SubmitApplication(e.ctx, local.ID.Hex(), other[0].ID.Hex(), req); err == nil {
		t.Error("a farmer applied to another municipality's program")
	}
}

func TestAdminUserListFiltersByPlaceCode(t *testing.T) {
	e := newAuditEnv(t)
	emails := func(rf, pf, mf string) map[string]bool {
		users, err := e.admin.ListUsers(e.ctx, e.super.ID.Hex(), "farmer", "", rf, pf, mf, "", "")
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, u := range users {
			m[u.Email] = true
		}
		return m
	}
	if got := emails("", "", e.tenantA.MunicipalityCode); !got["fa@x.com"] || got["fb@x.com"] {
		t.Errorf("by town: %v", got)
	}
	if got := emails(e.tenantA.RegionCode, e.tenantA.ProvinceCode, ""); !got["fa@x.com"] || !got["fb@x.com"] {
		t.Errorf("by region and province: %v", got)
	}
	if got := emails("", "", "9999999999"); len(got) != 0 {
		t.Errorf("an unknown place must match nothing: %v", got)
	}
	// Spellings are not codes: a name is not a place.
	if got := emails("", "", "Malaybalay"); len(got) != 0 {
		t.Errorf("a name was taken for a code: %v", got)
	}
}
