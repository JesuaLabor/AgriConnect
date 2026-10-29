package service

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func sp(s string) *string { return &s }

func (e *auditEnv) record(u *models.User, crop *models.Crop, price float64) *models.MarketPrice {
	e.t.Helper()
	p, err := e.price.CreatePriceRecord(e.ctx, u.ID.Hex(), models.CreateMarketPriceRequest{CropID: crop.ID.Hex(), Price: price, MarketLocation: "Public Market"})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestCropCatalogIsPlatformAdminOnly(t *testing.T) {
	e := newAuditEnv(t)
	c := e.mkCrop("Corn")
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	name := "Other"
	for _, u := range []*models.User{e.staffA, adminA, e.farmerA, e.noRegion} {
		id := u.ID.Hex()
		_, err := e.crops.CreateCrop(e.ctx, id, models.CropInput{Name: &name})
		e.wantForbidden(u.Email+" create", err)
		_, err = e.crops.UpdateCrop(e.ctx, id, c.ID.Hex(), models.CropInput{Name: &name})
		e.wantForbidden(u.Email+" update", err)
		_, err = e.crops.RetireCrop(e.ctx, id, c.ID.Hex())
		e.wantForbidden(u.Email+" retire", err)
		_, err = e.crops.ReactivateCrop(e.ctx, id, c.ID.Hex())
		e.wantForbidden(u.Email+" reactivate", err)
		_, err = e.crops.ListAll(e.ctx, id, models.CropFilter{})
		e.wantForbidden(u.Email+" list all", err)
		_, err = e.crops.ListUnmatched(e.ctx, id)
		e.wantForbidden(u.Email+" unmatched", err)
		_, err = e.crops.AssignUnmatched(e.ctx, id, models.AssignUnmatchedRequest{Name: "x", CropID: c.ID.Hex()})
		e.wantForbidden(u.Email+" assign", err)
		_, err = e.crops.PendingRequestCount(e.ctx, id)
		e.wantForbidden(u.Email+" pending count", err)
		_, err = e.crops.ApproveRequest(e.ctx, id, bson.NewObjectID().Hex(), models.ApproveCropRequestRequest{})
		e.wantForbidden(u.Email+" approve", err)
		_, err = e.crops.RejectRequest(e.ctx, id, bson.NewObjectID().Hex(), models.RejectCropRequestRequest{Note: "no"})
		e.wantForbidden(u.Email+" reject", err)
	}
	if got, _ := e.crops.ListActive(e.ctx, models.CropFilter{}); len(got) != 1 {
		t.Errorf("public list = %d crops", len(got))
	}
}

func TestCropDuplicatesAndValidation(t *testing.T) {
	e := newAuditEnv(t)
	super := e.super.ID.Hex()
	e.mkCrop("Sweet Potato", "Camote")
	dup := func(what, name string, local ...string) {
		t.Helper()
		_, err := e.crops.CreateCrop(e.ctx, super, models.CropInput{Name: &name, LocalNames: &local})
		if !errors.Is(err, repository.ErrDuplicateCrop) {
			t.Errorf("%s: err = %v, want duplicate", what, err)
		}
	}
	dup("same name", "Sweet Potato")
	dup("case and spacing", "  sweet   POTATO ")
	dup("local name of existing", "Camote")
	dup("accents and punctuation", "Cámote!")
	dup("new crop whose local name collides", "Yam", "camote")

	bad := func(what string, in models.CropInput) {
		t.Helper()
		if _, err := e.crops.CreateCrop(e.ctx, super, in); err == nil || errors.Is(err, repository.ErrDuplicateCrop) {
			t.Errorf("%s accepted (err %v)", what, err)
		}
	}
	name, one, cat, unit := "Okra", "O", models.CropCategory("nope"), "furlong"
	empty, long := "", strings.Repeat("a", 200)
	bad("no name", models.CropInput{Name: &empty})
	bad("one letter", models.CropInput{Name: &one})
	bad("digits only", models.CropInput{Name: sp("1234")})
	bad("bad category", models.CropInput{Name: &name, Category: &cat})
	bad("bad default unit", models.CropInput{Name: &name, DefaultUnit: &unit})
	bad("bad unit list", models.CropInput{Name: &name, Units: &[]string{"kg", "furlong"}})
	bad("default unit outside list", models.CropInput{Name: &name, Units: &[]string{"sack"}})
	bad("letters as emoji", models.CropInput{Name: &name, Emoji: sp("abc")})
	many := make([]string, 11)
	for i := range many {
		many[i] = strings.Repeat(string(rune('a'+i)), 3)
	}
	bad("too many local names", models.CropInput{Name: &name, LocalNames: &many})
	c, err := e.crops.CreateCrop(e.ctx, super, models.CropInput{Name: &long})
	if err != nil || len([]rune(c.Name)) != maxCropNameLen {
		t.Errorf("long name should be clipped to %d: %v %v", maxCropNameLen, c, err)
	}

	// Defaults: kg, "other".
	o, err := e.crops.CreateCrop(e.ctx, super, models.CropInput{Name: &name})
	if err != nil || o.DefaultUnit != "kg" || o.Category != models.CropOther || !o.Active || len(o.Units) != 1 {
		t.Errorf("defaults: %+v %v", o, err)
	}

	// Update: collide with another crop, no-op, change emoji and clear it.
	other := e.mkCrop("Ginger")
	if _, err := e.crops.UpdateCrop(e.ctx, super, other.ID.Hex(), models.CropInput{Name: sp("Camote")}); !errors.Is(err, repository.ErrDuplicateCrop) {
		t.Errorf("rename onto another crop's local name: %v", err)
	}
	if _, err := e.crops.UpdateCrop(e.ctx, super, other.ID.Hex(), models.CropInput{Name: sp("Ginger")}); err == nil {
		t.Error("no-op update accepted")
	}
	u, err := e.crops.UpdateCrop(e.ctx, super, other.ID.Hex(), models.CropInput{Emoji: sp("🫚")})
	if err != nil || u.Emoji != "🫚" {
		t.Fatalf("set emoji: %+v %v", u, err)
	}
	if u, err = e.crops.UpdateCrop(e.ctx, super, other.ID.Hex(), models.CropInput{Emoji: sp("")}); err != nil || u.Emoji != "" {
		t.Errorf("clear emoji: %+v %v", u, err)
	}
}

func TestCreatePriceNeedsCatalogCrop(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	id := e.staffA.ID.Hex()
	try := func(what string, r models.CreateMarketPriceRequest) error {
		t.Helper()
		_, err := e.price.CreatePriceRecord(e.ctx, id, r)
		if err == nil {
			t.Errorf("%s accepted", what)
		}
		return err
	}
	try("free-text crop", models.CreateMarketPriceRequest{CropName: "Corn", Price: 20})
	try("unknown crop", models.CreateMarketPriceRequest{CropID: bson.NewObjectID().Hex(), Price: 20})
	try("unit the crop does not allow", models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, Unit: "ton"})
	try("zero price", models.CreateMarketPriceRequest{CropID: corn.ID.Hex()})
	try("absurd price", models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 5_000_000})
	try("future date", models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, RecordedAt: time.Now().AddDate(0, 0, 5).Format("2006-01-02")})
	try("two years ago", models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, RecordedAt: time.Now().AddDate(-2, 0, 0).Format("2006-01-02")})
	try("garbage date", models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 20, RecordedAt: "yesterday"})
	if n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{}); n != 0 {
		t.Fatalf("%d records written by rejected requests", n)
	}

	// Name, category and unit come from the catalog, not the request.
	p, err := e.price.CreatePriceRecord(e.ctx, id, models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), CropName: "Fake", Category: "Fake", Price: 20, MarketLocation: "  Town   market "})
	if err != nil {
		t.Fatal(err)
	}
	if p.CropName != "Corn" || p.Category != "Other" || p.Unit != "kg" || p.CropID != corn.ID || p.MarketLocation != "Town market" {
		t.Errorf("stored record: %+v", p)
	}
	if _, err := e.price.CreatePriceRecord(e.ctx, id, models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 900, Unit: "SACK"}); err != nil {
		t.Errorf("allowed unit (any case): %v", err)
	}
}

func TestRetiredCropKeepsHistoryButTakesNoNewPrices(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	e.record(e.staffA, corn, 20)
	if _, err := e.crops.RetireCrop(e.ctx, e.super.ID.Hex(), corn.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.crops.RetireCrop(e.ctx, e.super.ID.Hex(), corn.ID.Hex()); err == nil {
		t.Error("retiring twice accepted")
	}
	if _, err := e.price.CreatePriceRecord(e.ctx, e.staffA.ID.Hex(), models.CreateMarketPriceRequest{CropID: corn.ID.Hex(), Price: 21}); err == nil {
		t.Error("price recorded for a retired crop")
	}
	hist, err := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: corn.ID.Hex()})
	if err != nil || len(hist) != 1 {
		t.Errorf("history of a retired crop: %d %v", len(hist), err)
	}
	if act, _ := e.crops.ListActive(e.ctx, models.CropFilter{}); len(act) != 0 {
		t.Error("retired crop still in the public list")
	}
	all, _ := e.crops.ListAll(e.ctx, e.super.ID.Hex(), models.CropFilter{})
	if len(all) != 1 || all[0].Active || all[0].PriceCount != 1 {
		t.Errorf("admin list: %+v", all)
	}
	// A retired crop still blocks duplicates, and a request for it points at reactivation.
	if _, err := e.crops.CreateCrop(e.ctx, e.super.ID.Hex(), models.CropInput{Name: sp("corn")}); !errors.Is(err, repository.ErrDuplicateCrop) {
		t.Errorf("duplicate of retired crop: %v", err)
	}
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Corn"}); !errors.Is(err, ErrCropExists) {
		t.Errorf("request for retired crop: %v", err)
	}
	if _, err := e.crops.ReactivateCrop(e.ctx, e.super.ID.Hex(), corn.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	e.record(e.staffA, corn, 22)
}

func TestRenamingACropRefreshesItsRecords(t *testing.T) {
	e := newAuditEnv(t)
	c := e.mkCrop("Maize")
	e.record(e.staffA, c, 20)
	cat := models.CropGrains
	if _, err := e.crops.UpdateCrop(e.ctx, e.super.ID.Hex(), c.ID.Hex(), models.CropInput{Name: sp("Corn"), Category: &cat}); err != nil {
		t.Fatal(err)
	}
	e.price.cache.Clear()
	hist, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: c.ID.Hex()})
	if len(hist) != 1 || hist[0].CropName != "Corn" || hist[0].Category != "Grains & Cereals" {
		t.Errorf("records after rename: %+v", hist)
	}
	if got := e.list(e.super, models.AuditQuery{Action: models.AuditCropUpdate}); len(got) != 1 || got[0].Changes["name"] != [2]string{"Maize", "Corn"} {
		t.Errorf("crop.update audit: %+v", got)
	}
}

func TestPriceEditAndDelete(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	p := e.record(e.staffA, corn, 20)
	id := p.ID.Hex()
	newPrice := 25.5

	// Anyone else is refused, and the refusal is audited.
	noPerm := e.staffWith(e.tenantA, "np@x.com", models.PermAuditView)
	for _, u := range []*models.User{e.staffB, e.noRegion, e.farmerA, e.super, noPerm} {
		_, err := e.price.UpdatePriceRecord(e.ctx, u.ID.Hex(), id, models.UpdateMarketPriceRequest{Price: &newPrice})
		e.wantForbidden(u.Email+" update", err)
	}
	for _, u := range []*models.User{e.staffB, e.noRegion, e.farmerA, noPerm} {
		e.wantForbidden(u.Email+" delete", e.price.DeletePriceRecord(e.ctx, u.ID.Hex(), id, models.DeleteMarketPriceRequest{Reason: "wrong"}))
	}
	if e.count(models.AuditPriceUpdate, models.AuditOutcomeDenied) != 5 || e.count(models.AuditPriceDelete, models.AuditOutcomeDenied) != 4 {
		t.Errorf("denied logged: update %d delete %d", e.count(models.AuditPriceUpdate, models.AuditOutcomeDenied), e.count(models.AuditPriceDelete, models.AuditOutcomeDenied))
	}
	if got, _ := e.price.priceRepo.FindByID(e.ctx, p.ID); got.Price != 20 || got.Edited {
		t.Fatalf("a refused edit changed the record: %+v", got)
	}

	// Validation.
	for what, r := range map[string]models.UpdateMarketPriceRequest{
		"empty":        {},
		"same values":  {Price: &p.Price},
		"zero price":   {Price: new(float64)},
		"bad unit":     {Unit: sp("furlong")},
		"unit of crop": {Unit: sp("ton")},
		"future date":  {RecordedAt: sp(time.Now().AddDate(0, 0, 9).Format("2006-01-02"))},
	} {
		if _, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), id, r); err == nil {
			t.Errorf("%s accepted", what)
		}
	}

	// A colleague (and the municipality admin) may edit at any time; the old price is still in the audit trail.
	cached, _ := e.price.GetLatestPrice(e.ctx, PriceQuery{CropID: corn.ID.Hex()})
	if cached.Price != 20 {
		t.Fatal("setup: latest price")
	}
	u, err := e.price.UpdatePriceRecord(e.ctx, e.staffA2.ID.Hex(), id, models.UpdateMarketPriceRequest{Price: &newPrice, Unit: sp("sack"), Source: sp(" DA ")})
	if err != nil {
		t.Fatal(err)
	}
	if u.Price != 25.5 || u.Unit != "sack" || u.Source != "DA" || !u.Edited || u.LastEditedAt == nil || u.CropName != "Corn" || u.RecordedBy != e.staffA.ID {
		t.Errorf("edited record: %+v", u)
	}
	if latest, _ := e.price.GetLatestPrice(e.ctx, PriceQuery{CropID: corn.ID.Hex()}); latest.Price != 25.5 {
		t.Errorf("latest price served from a stale cache: %v", latest.Price)
	}
	ups := e.list(adminA, models.AuditQuery{Action: models.AuditPriceUpdate, Outcome: models.AuditOutcomeSuccess})
	if len(ups) != 1 || ups[0].ActorID != e.staffA2.ID || ups[0].TenantID != e.tenantA.ID ||
		ups[0].Changes["price"] != [2]string{"20.00", "25.50"} || ups[0].Changes["unit"] != [2]string{"kg", "sack"} {
		t.Errorf("update audit: %+v", ups)
	}
	if _, err := e.price.UpdatePriceRecord(e.ctx, adminA.ID.Hex(), id, models.UpdateMarketPriceRequest{MarketLocation: sp("Plaza")}); err != nil {
		t.Errorf("tenant admin edit: %v", err)
	}

	// Delete needs a reason; the Platform Admin may hide but the record then is gone for everyone.
	if err := e.price.DeletePriceRecord(e.ctx, e.staffA.ID.Hex(), id, models.DeleteMarketPriceRequest{Reason: " "}); err == nil {
		t.Error("delete without reason accepted")
	}
	if err := e.price.DeletePriceRecord(e.ctx, e.super.ID.Hex(), id, models.DeleteMarketPriceRequest{Reason: "Obvious typo"}); err != nil {
		t.Fatal(err)
	}
	if hist, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: corn.ID.Hex()}); len(hist) != 0 {
		t.Errorf("hidden record still listed: %+v", hist)
	}
	if _, err := e.price.GetLatestPrice(e.ctx, PriceQuery{CropID: corn.ID.Hex()}); err == nil {
		t.Error("hidden record still the latest price")
	}
	if err := e.price.DeletePriceRecord(e.ctx, e.staffA.ID.Hex(), id, models.DeleteMarketPriceRequest{Reason: "again"}); !errors.Is(err, ErrPriceNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), id, models.UpdateMarketPriceRequest{Price: &newPrice}); !errors.Is(err, ErrPriceNotFound) {
		t.Errorf("edit of hidden record: %v", err)
	}
	if n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{"_id": p.ID, "deleted_at": bson.M{"$exists": true}}); n != 1 {
		t.Error("record should be soft-deleted, not removed")
	}
	dels := e.list(adminA, models.AuditQuery{Action: models.AuditPriceDelete, Outcome: models.AuditOutcomeSuccess})
	if len(dels) != 1 || dels[0].Note != "Obvious typo" || dels[0].TenantID != e.tenantA.ID || dels[0].ActorRole != string(models.RoleSuperAdmin) {
		t.Errorf("delete audit (must reach the owning municipality): %+v", dels)
	}
	if cnt, _ := e.price.priceRepo.CountByCrop(e.ctx, corn.ID); cnt != 0 {
		t.Errorf("hidden records counted: %d", cnt)
	}
}

func TestLegacyTenantlessPriceIsImmutableForStaff(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	p := e.record(e.staffA, corn, 20)
	if _, err := e.db.Collection("market_prices").UpdateOne(e.ctx, bson.M{"_id": p.ID}, bson.M{"$unset": bson.M{"tenant_id": ""}}); err != nil {
		t.Fatal(err)
	}
	price := 30.0
	_, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &price})
	e.wantForbidden("staff editing a tenantless record", err)
	e.wantForbidden("staff deleting a tenantless record", e.price.DeletePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.DeleteMarketPriceRequest{Reason: "x y"}))
}

func TestPriceListFiltersAreEscapedAndScoped(t *testing.T) {
	e := newAuditEnv(t)
	corn, rice := e.mkCrop("Corn"), e.mkCrop("Rice")
	e.record(e.staffA, corn, 20)
	e.record(e.staffB, corn, 22)
	e.record(e.staffA, rice, 50)
	if h, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: corn.ID.Hex()}); len(h) != 2 {
		t.Errorf("by crop: %d", len(h))
	}
	if h, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: corn.ID.Hex(), TenantID: e.tenantB.ID.Hex()}); len(h) != 1 || h[0].TenantID != e.tenantB.ID {
		t.Errorf("by tenant: %+v", h)
	}
	if h, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropName: ".*"}); len(h) != 0 {
		t.Errorf("regex in crop name matched %d records", len(h))
	}
	if h, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{Region: ".*"}); len(h) != 0 {
		t.Errorf("regex in region matched %d records", len(h))
	}
	if h, _ := e.price.ListPriceHistory(e.ctx, PriceQuery{CropName: "rice"}); len(h) != 1 {
		t.Errorf("legacy name filter: %d", len(h))
	}
	if _, err := e.price.ListPriceHistory(e.ctx, PriceQuery{CropID: "zzz"}); err == nil {
		t.Error("bad crop id accepted")
	}
	if _, err := e.price.GetLatestPrice(e.ctx, PriceQuery{}); err == nil {
		t.Error("latest without a crop accepted")
	}
}

func TestCropRequests(t *testing.T) {
	e := newAuditEnv(t)
	super := e.super.ID.Hex()
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	e.mkCrop("Corn", "Mais")
	req := func(u *models.User, name string) (*models.CropRequest, error) {
		return e.crops.CreateRequest(e.ctx, u.ID.Hex(), models.CreateCropRequestRequest{Name: name, Category: models.CropVegetable, Unit: "kg", Notes: "sold at our market"})
	}

	// Who may ask.
	noPerm := e.staffWith(e.tenantA, "np@x.com", models.PermAuditView)
	for _, u := range []*models.User{e.farmerA, e.noRegion, e.super, noPerm} {
		_, err := req(u, "Okra")
		e.wantForbidden(u.Email+" request", err)
	}
	// What may be asked.
	if _, err := req(e.staffA, "x"); err == nil {
		t.Error("one-letter request accepted")
	}
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Okra", Category: "nope"}); err == nil {
		t.Error("bad category accepted")
	}
	if _, err := req(e.staffA, " MAIS "); !errors.Is(err, ErrCropExists) {
		t.Errorf("request for a crop already listed (by local name): %v", err)
	}
	a, err := req(e.staffA, "Okra")
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != models.CropRequestPending || a.TenantID != e.tenantA.ID || a.TenantName != "Malaybalay City" || a.RequestedByName == "" {
		t.Errorf("request: %+v", a)
	}
	if _, err := req(e.staffA2, "okra"); !errors.Is(err, repository.ErrDuplicateCropRequest) {
		t.Errorf("second pending request of the same tenant and crop: %v", err)
	}
	b, err := req(e.staffB, "Okra") // another municipality may ask for the same crop
	if err != nil {
		t.Fatal(err)
	}

	// Visibility: a team sees its own, the Platform Admin sees all.
	if l, _ := e.crops.ListRequests(e.ctx, e.staffA.ID.Hex(), ""); len(l) != 1 || l[0].ID != a.ID {
		t.Errorf("team A sees %+v", l)
	}
	if l, _ := e.crops.ListRequests(e.ctx, super, "pending"); len(l) != 2 {
		t.Errorf("platform admin sees %d", len(l))
	}
	if _, err := e.crops.ListRequests(e.ctx, e.farmerA.ID.Hex(), ""); err == nil {
		t.Error("farmer listed requests")
	}
	if _, err := e.crops.ListRequests(e.ctx, super, "bogus"); err == nil {
		t.Error("bad status filter accepted")
	}
	if n, _ := e.crops.PendingRequestCount(e.ctx, super); n != 2 {
		t.Errorf("pending count %d", n)
	}

	// Approval with corrections creates the crop and tells the requester and their admin (not the other tenant).
	cat, nm := models.CropVegetable, "Okra"
	res, err := e.crops.ApproveRequest(e.ctx, super, a.ID.Hex(), models.ApproveCropRequestRequest{CropInput: models.CropInput{Name: &nm, Category: &cat, LocalNames: &[]string{"Lady Finger"}, Emoji: sp("🥒")}, Note: "added"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != models.CropRequestApproved || res.CropID.IsZero() || res.DecisionNote != "added" {
		t.Errorf("approved: %+v", res)
	}
	crop, _ := e.crops.crops.FindByID(e.ctx, res.CropID)
	if !crop.Active || crop.Name != "Okra" || crop.Emoji != "🥒" || len(crop.LocalNames) != 1 {
		t.Errorf("created crop: %+v", crop)
	}
	notes := func(u *models.User) int {
		l, _ := e.crops.notifs.ListUserNotifications(e.ctx, u.ID, 20)
		return len(l)
	}
	if notes(e.staffA) != 1 || notes(adminA) != 1 || notes(e.staffB) != 0 || notes(e.staffA2) != 0 {
		t.Errorf("notifications: requester %d admin %d other tenant %d colleague %d", notes(e.staffA), notes(adminA), notes(e.staffB), notes(e.staffA2))
	}
	if _, err := e.crops.ApproveRequest(e.ctx, super, a.ID.Hex(), models.ApproveCropRequestRequest{}); !errors.Is(err, repository.ErrCropRequestDecided) {
		t.Errorf("approving twice: %v", err)
	}
	if _, err := e.crops.RejectRequest(e.ctx, super, a.ID.Hex(), models.RejectCropRequestRequest{Note: "late"}); !errors.Is(err, repository.ErrCropRequestDecided) {
		t.Errorf("rejecting an approved request: %v", err)
	}
	// Staff can price the new crop at once.
	e.record(e.staffA, crop, 80)

	// B's request is for a crop that now exists: link it instead of creating a duplicate.
	if _, err := e.crops.ApproveRequest(e.ctx, super, b.ID.Hex(), models.ApproveCropRequestRequest{LinkCropID: bson.NewObjectID().Hex()}); err == nil {
		t.Error("linking to an unknown crop accepted")
	}
	if l, err := e.crops.ApproveRequest(e.ctx, super, b.ID.Hex(), models.ApproveCropRequestRequest{LinkCropID: crop.ID.Hex()}); err != nil || l.CropID != crop.ID {
		t.Errorf("link: %+v %v", l, err)
	}
	if all, _ := e.crops.ListAll(e.ctx, super, models.CropFilter{}); len(all) != 2 {
		t.Errorf("catalog has %d crops, want 2 (no duplicate from linking)", len(all))
	}
}

func TestCropRequestApprovalFailureKeepsItPending(t *testing.T) {
	e := newAuditEnv(t)
	super := e.super.ID.Hex()
	r, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Okra"})
	if err != nil {
		t.Fatal(err)
	}
	// Bad corrections are refused before the request is consumed.
	if _, err := e.crops.ApproveRequest(e.ctx, super, r.ID.Hex(), models.ApproveCropRequestRequest{CropInput: models.CropInput{Units: &[]string{"furlong"}}}); err == nil {
		t.Fatal("bad correction accepted")
	}
	// A crop with the same name appears meanwhile: approval fails on the duplicate and the request is released.
	e.mkCrop("Okra")
	if _, err := e.crops.ApproveRequest(e.ctx, super, r.ID.Hex(), models.ApproveCropRequestRequest{}); !errors.Is(err, repository.ErrDuplicateCrop) {
		t.Fatalf("approve onto a duplicate: %v", err)
	}
	if l, _ := e.crops.ListRequests(e.ctx, super, "pending"); len(l) != 1 {
		t.Fatalf("request lost after failed approval: %+v", l)
	}
	// Reject needs a note.
	if _, err := e.crops.RejectRequest(e.ctx, super, r.ID.Hex(), models.RejectCropRequestRequest{}); err == nil {
		t.Error("reject without note accepted")
	}
	got, err := e.crops.RejectRequest(e.ctx, super, r.ID.Hex(), models.RejectCropRequestRequest{Note: "Already listed"})
	if err != nil || got.Status != models.CropRequestRejected || got.DecisionNote != "Already listed" {
		t.Fatalf("reject: %+v %v", got, err)
	}
	if l, _ := e.crops.notifs.ListUserNotifications(e.ctx, e.staffA.ID, 20); len(l) != 1 || !strings.Contains(l[0].Message, "Already listed") {
		t.Errorf("rejection notice: %+v", l)
	}
	// A rejected request frees the slot for a new one.
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Okra Red"}); err != nil {
		t.Error(err)
	}
}

func TestConcurrentDecisionsHaveOneWinner(t *testing.T) {
	e := newAuditEnv(t)
	super := e.super.ID.Hex()
	r, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Okra"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = e.crops.ApproveRequest(e.ctx, super, r.ID.Hex(), models.ApproveCropRequestRequest{})
			} else {
				_, err = e.crops.RejectRequest(e.ctx, super, r.ID.Hex(), models.RejectCropRequestRequest{Note: "no thanks"})
			}
			if err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d decisions succeeded, want exactly 1", wins)
	}
	all, _ := e.crops.ListAll(e.ctx, super, models.CropFilter{})
	got, _ := e.crops.requests.FindByID(e.ctx, r.ID)
	if (got.Status == models.CropRequestApproved) != (len(all) == 1) {
		t.Errorf("status %q but %d crops in the catalog", got.Status, len(all))
	}
}

func TestCropRequestDailyLimitIsPerMunicipality(t *testing.T) {
	e := newAuditEnv(t)
	names := []string{"Okra", "Squash", "Radish", "Ampalaya", "Pechay", "Sitaw", "Bell Pepper", "Chayote", "Lettuce", "Carrot"}
	for _, n := range names {
		if _, err := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: n}); err != nil {
			t.Fatal(n, err)
		}
	}
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA2.ID.Hex(), models.CreateCropRequestRequest{Name: "Celery"}); !errors.Is(err, ErrCropRequestLimit) {
		t.Errorf("11th request of the day (from a colleague): %v", err)
	}
	if _, err := e.crops.CreateRequest(e.ctx, e.staffB.ID.Hex(), models.CreateCropRequestRequest{Name: "Celery"}); err != nil {
		t.Errorf("another municipality is not affected: %v", err)
	}
	// Requests older than a day stop counting.
	if _, err := e.db.Collection("crop_requests").UpdateMany(e.ctx, bson.M{"tenant_id": e.tenantA.ID}, bson.M{"$set": bson.M{"created_at": time.Now().Add(-25 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.crops.CreateRequest(e.ctx, e.staffA2.ID.Hex(), models.CreateCropRequestRequest{Name: "Celery"}); err != nil {
		t.Errorf("after 24h: %v", err)
	}
}

func TestMigrateCropCatalog(t *testing.T) {
	e := newAuditEnv(t)
	coll := e.db.Collection("market_prices")
	legacy := func(name string) {
		t.Helper()
		if _, err := coll.InsertOne(e.ctx, bson.M{"crop_name": name, "category": "Old", "unit": "kg", "price": 10.0, "region": region, "tenant_id": e.tenantA.ID, "recorded_at": time.Now(), "created_at": time.Now(), "updated_at": time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Yellow Corn (Mais)", "yellow corn", "Palay (Paddy Rice)", "Banana (Lakatan)", "Dragonfruit", "Corn (Mais)"} {
		legacy(n)
	}
	// "Corn (Mais)" is ambiguous only if two crops match; add two crops sharing words with it.
	e.mkCrop("Mango", "Corn")
	rep, err := e.crops.MigrateCropCatalog(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Seeded != len(seedCrops) {
		t.Errorf("seeded %d, want %d", rep.Seeded, len(seedCrops))
	}
	linked := func(name string) bool {
		n, _ := coll.CountDocuments(e.ctx, bson.M{"crop_name": name, "crop_id": bson.M{"$exists": true}})
		return n > 0
	}
	if rep.Linked != 4 || !linked("Yellow Corn") || !linked("Palay") || !linked("Banana") {
		t.Errorf("report %+v", rep)
	}
	un, _ := e.crops.ListUnmatched(e.ctx, e.super.ID.Hex())
	names := map[string]int64{}
	for _, u := range un {
		names[u.Name] = u.Count
	}
	if len(un) != 2 || names["Dragonfruit"] != 1 || names["Corn (Mais)"] != 1 {
		t.Errorf("unmatched (unknown and ambiguous names must wait for a person): %+v", un)
	}
	// Categories are rewritten from the catalog.
	var p models.MarketPrice
	_ = coll.FindOne(e.ctx, bson.M{"crop_name": "Banana"}).Decode(&p)
	if p.Category != "Fruits" {
		t.Errorf("category after link: %q", p.Category)
	}

	// Idempotent.
	rep2, err := e.crops.MigrateCropCatalog(e.ctx)
	if err != nil || rep2.Seeded != 0 || rep2.Linked != 0 {
		t.Errorf("second run: %+v %v", rep2, err)
	}
	if n, _ := e.db.Collection("crops").CountDocuments(e.ctx, bson.M{}); int(n) != len(seedCrops)+1 {
		t.Errorf("%d crops after two runs", n)
	}

	// Manual assignment links by name, ignoring case, and only unlinked records.
	dragon := e.mkCrop("Dragon Fruit")
	if _, err := e.crops.AssignUnmatched(e.ctx, e.super.ID.Hex(), models.AssignUnmatchedRequest{Name: "dragonfruit", CropID: dragon.ID.Hex()}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.crops.AssignUnmatched(e.ctx, e.super.ID.Hex(), models.AssignUnmatchedRequest{Name: "dragonfruit", CropID: dragon.ID.Hex()}); err == nil {
		t.Error("assigning a name with nothing left to assign accepted")
	}
	if got := e.list(e.super, models.AuditQuery{Action: models.AuditCropAssign}); len(got) != 1 {
		t.Errorf("assign audit: %+v", got)
	}
	if un, _ := e.crops.ListUnmatched(e.ctx, e.super.ID.Hex()); len(un) != 1 {
		t.Errorf("unmatched after assign: %+v", un)
	}
}

func TestCropCatalogAudit(t *testing.T) {
	e := newAuditEnv(t)
	c := e.mkCrop("Okra")
	_, _ = e.crops.RetireCrop(e.ctx, e.super.ID.Hex(), c.ID.Hex())
	_, _ = e.crops.ReactivateCrop(e.ctx, e.super.ID.Hex(), c.ID.Hex())
	r, _ := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Squash"})
	_, _ = e.crops.ApproveRequest(e.ctx, e.super.ID.Hex(), r.ID.Hex(), models.ApproveCropRequestRequest{})
	r2, _ := e.crops.CreateRequest(e.ctx, e.staffA.ID.Hex(), models.CreateCropRequestRequest{Name: "Radish"})
	_, _ = e.crops.RejectRequest(e.ctx, e.super.ID.Hex(), r2.ID.Hex(), models.RejectCropRequestRequest{Note: "no"})
	want := map[string]int{models.AuditCropCreate: 2, models.AuditCropRetire: 1, models.AuditCropReactivate: 1, models.AuditCropRequest: 2, models.AuditCropReqApprove: 1, models.AuditCropReqReject: 1}
	for action, n := range want {
		if got := e.count(action, models.AuditOutcomeSuccess); got != n {
			t.Errorf("%s logged %d times, want %d", action, got, n)
		}
	}
	// The requesting municipality can read the request events about itself; another one cannot.
	adminA, adminB := e.adminOf(e.tenantA, "ta@x.com"), e.adminOf(e.tenantB, "tb@x.com")
	if got := e.list(adminA, models.AuditQuery{Action: models.AuditCropReqReject}); len(got) != 1 {
		t.Errorf("tenant A sees %d rejections", len(got))
	}
	if got := e.list(adminB, models.AuditQuery{Action: models.AuditCropReqReject}); len(got) != 0 {
		t.Errorf("tenant B sees %d foreign rejections", len(got))
	}
	if got := e.list(adminA, models.AuditQuery{Action: models.AuditCropCreate}); len(got) != 0 {
		t.Error("platform-level catalog events leaked to a municipality")
	}
}
