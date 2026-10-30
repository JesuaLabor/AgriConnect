package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMedian(t *testing.T) {
	for _, c := range []struct {
		in   []float64
		want float64
	}{
		{[]float64{5}, 5}, {[]float64{3, 1, 2}, 2}, {[]float64{4, 1, 3, 2}, 2.5}, {[]float64{7, 7, 7, 100}, 7}, {[]float64{20, 25, 30}, 25},
	} {
		in := append([]float64(nil), c.in...)
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %v, want %v", in, got, c.want)
		}
		for i := range in {
			if in[i] != c.in[i] {
				t.Errorf("median reordered its input %v -> %v", in, c.in)
			}
		}
	}
}

// seedPrices inserts visible price records straight into the collection (so dates and regions can be chosen).
func (e *auditEnv) seedPrices(crop *models.Crop, reg, unit string, daysAgo int, prices ...float64) {
	e.t.Helper()
	for _, p := range prices {
		doc := bson.M{
			"crop_id": crop.ID, "crop_name": crop.Name, "category": "Other", "unit": unit, "price": p, "region": reg, "region_code": regionCodeOf("", reg),
			"market_location": "Seed", "recorded_at": time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -daysAgo),
			"tenant_id": e.tenantB.ID, "created_at": time.Now(), "updated_at": time.Now(),
		}
		if _, err := e.db.Collection("market_prices").InsertOne(e.ctx, doc); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *auditEnv) create(u *models.User, crop *models.Crop, price float64, confirm bool) (*models.MarketPrice, error) {
	return e.price.CreatePriceRecord(e.ctx, u.ID.Hex(), models.CreateMarketPriceRequest{CropID: crop.ID.Hex(), Price: price, Unit: "kg", MarketLocation: "Plaza", ConfirmOutlier: confirm})
}

func TestOutlierWarning(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	e.seedPrices(corn, region, "kg", 2, 20, 25, 30) // median 25: usual band 8.33 to 75

	for _, ok := range []float64{25, 75, 8.34, 9} {
		if _, err := e.create(e.staffA, corn, ok, false); err != nil {
			t.Errorf("₱%v inside the band was refused: %v", ok, err)
		}
	}
	var oe *OutlierError
	for _, bad := range []float64{75.01, 999999, 8.32, 0.5} {
		_, err := e.create(e.staffA, corn, bad, false)
		if !errors.As(err, &oe) || oe.Median != 25 || oe.Count < 3 {
			t.Errorf("₱%v outside the band: err = %v", bad, err)
		}
	}
	if n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{"price": 999999}); n != 0 {
		t.Error("an unconfirmed outlier was saved")
	}

	// Confirming saves it, flags it and leaves a note in the audit trail.
	p, err := e.create(e.staffA, corn, 900, true)
	if err != nil || !p.OutlierConfirmed {
		t.Fatalf("confirmed outlier: %+v %v", p, err)
	}
	got := e.list(e.staffA, models.AuditQuery{Action: models.AuditPriceRecord})
	found := false
	for _, g := range got {
		found = found || strings.Contains(g.Note, "Outlier confirmed")
	}
	if !found {
		t.Errorf("no outlier note in the audit trail: %+v", got)
	}
	// A normal price is never flagged even when the confirm flag is sent.
	if p, err := e.create(e.staffA, corn, 26, true); err != nil || p.OutlierConfirmed {
		t.Errorf("normal price with confirm: %+v %v", p, err)
	}
}

func TestOutlierEvidenceRules(t *testing.T) {
	e := newAuditEnv(t)

	few := e.mkCrop("Few")
	e.seedPrices(few, region, "kg", 1, 20, 22) // only two records
	if _, err := e.create(e.staffA, few, 5000, false); err != nil {
		t.Errorf("judged with too few records: %v", err)
	}

	other := e.mkCrop("Other crop")
	e.seedPrices(other, "Region Y", "kg", 1, 1000, 1000, 1000) // another region
	e.seedPrices(other, region, "sack", 1, 1000, 1000, 1000)   // another unit
	e.seedPrices(other, region, "kg", 40, 1000, 1000, 1000)    // too old
	if _, err := e.create(e.staffA, other, 20, false); err != nil {
		t.Errorf("records of another region, unit or age counted: %v", err)
	}

	gone := e.mkCrop("Gone")
	e.seedPrices(gone, region, "kg", 1, 1000, 1000, 1000)
	if _, err := e.db.Collection("market_prices").UpdateMany(e.ctx, bson.M{"crop_id": gone.ID}, bson.M{"$set": bson.M{"deleted_at": time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.create(e.staffA, gone, 20, false); err != nil {
		t.Errorf("hidden records counted: %v", err)
	}

	// Back-filling a record older than the window is not judged.
	old := e.mkCrop("Old")
	e.seedPrices(old, region, "kg", 1, 20, 20, 20)
	_, err := e.price.CreatePriceRecord(e.ctx, e.staffA.ID.Hex(), models.CreateMarketPriceRequest{
		CropID: old.ID.Hex(), Price: 900, Unit: "kg", RecordedAt: time.Now().AddDate(0, 0, -45).Format("2006-01-02"),
	})
	if err != nil {
		t.Errorf("back-filled record was judged: %v", err)
	}
}

func TestOutlierOnEdit(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	e.seedPrices(corn, region, "kg", 2, 20, 25)
	p, err := e.create(e.staffA, corn, 30, false)
	if err != nil {
		t.Fatal(err)
	}
	big := 900.0
	// Three records exist, but the record being edited is not part of its own reference: two others, so no judgement.
	if _, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &big}); err != nil {
		t.Fatalf("a record was compared with itself: %v", err)
	}
	e.seedPrices(corn, region, "kg", 1, 24)
	var oe *OutlierError
	big2 := 950.0
	if _, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &big2}); !errors.As(err, &oe) {
		t.Fatalf("edit to an outlier: %v", err)
	}
	if got, _ := e.price.priceRepo.FindByID(e.ctx, p.ID); got.Price != 900 {
		t.Errorf("a refused edit changed the record: %v", got.Price)
	}
	u, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &big2, ConfirmOutlier: true})
	if err != nil || !u.OutlierConfirmed || u.Price != 950 {
		t.Fatalf("confirmed edit: %+v %v", u, err)
	}
	// Editing the market name does not re-judge the price and keeps the flag; a normal price clears it.
	loc := "Plaza 2"
	if u, err = e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{MarketLocation: &loc}); err != nil || !u.OutlierConfirmed {
		t.Errorf("location edit: %+v %v", u, err)
	}
	normal := 26.0
	if u, err = e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &normal}); err != nil || u.OutlierConfirmed {
		t.Errorf("flag not cleared by a normal price: %+v %v", u, err)
	}
}

func TestPriceReference(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	ref, err := e.price.Reference(e.ctx, corn.ID.Hex(), "KG", region, "")
	if err != nil || ref.Enough || ref.Count != 0 || ref.WindowDays != 30 {
		t.Fatalf("empty reference: %+v %v", ref, err)
	}
	e.seedPrices(corn, region, "kg", 3, 20, 25, 30, 31)
	e.price.cache.Clear()
	ref, _ = e.price.Reference(e.ctx, corn.ID.Hex(), "kg", region, "")
	if !ref.Enough || ref.Count != 4 || ref.Median != 27.5 || ref.Low != 9.17 || ref.High != 82.5 {
		t.Errorf("reference: %+v", ref)
	}
	for _, bad := range [][3]string{{"zzz", "kg", region}, {corn.ID.Hex(), "", region}, {corn.ID.Hex(), "kg", " "}} {
		if _, err := e.price.Reference(e.ctx, bad[0], bad[1], bad[2], ""); err == nil || !strings.HasPrefix(err.Error(), "invalid ") {
			t.Errorf("bad input %v: %v", bad, err)
		}
	}
	// A new record changes the cached reference.
	e.record(e.staffA, corn, 28)
	if ref, _ = e.price.Reference(e.ctx, corn.ID.Hex(), "kg", region, ""); ref.Count != 5 {
		t.Errorf("reference served stale after a write: %+v", ref)
	}
}

func TestEditHistory(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	p := e.record(e.staffA, corn, 20)
	if p.OriginalPrice != nil || p.EditCount != 0 {
		t.Fatalf("fresh record: %+v", p)
	}
	edit := func(price float64) *models.MarketPrice {
		t.Helper()
		u, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &price})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	u := edit(25)
	if u.OriginalPrice == nil || *u.OriginalPrice != 20 || u.OriginalUnit != "kg" || u.EditCount != 1 || !u.Edited {
		t.Errorf("first edit: %+v", u)
	}
	u = edit(27)
	if *u.OriginalPrice != 20 || u.EditCount != 2 {
		t.Errorf("second edit must keep the original and count: %+v", u)
	}
	same := 27.0
	if _, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Price: &same}); err == nil {
		t.Error("no-op edit accepted")
	}
	if got, _ := e.price.priceRepo.FindByID(e.ctx, p.ID); got.EditCount != 2 {
		t.Errorf("a no-op edit was counted: %d", got.EditCount)
	}
	unit := "sack"
	if u, _ = e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), p.ID.Hex(), models.UpdateMarketPriceRequest{Unit: &unit}); u.EditCount != 3 || u.Unit != "sack" || u.OriginalUnit != "kg" {
		t.Errorf("unit edit: %+v", u)
	}

	// A record edited before this feature has no original; it must not get a wrong one.
	legacy := e.record(e.staffA, corn, 30)
	if _, err := e.db.Collection("market_prices").UpdateOne(e.ctx, bson.M{"_id": legacy.ID}, bson.M{"$set": bson.M{"edited": true}}); err != nil {
		t.Fatal(err)
	}
	np := 31.0
	lu, err := e.price.UpdatePriceRecord(e.ctx, e.staffA.ID.Hex(), legacy.ID.Hex(), models.UpdateMarketPriceRequest{Price: &np})
	if err != nil || lu.OriginalPrice != nil || lu.OriginalUnit != "" {
		t.Errorf("legacy edited record got an original: %+v %v", lu, err)
	}

	// Public JSON exposes the original and count but never who edited or why something was deleted.
	b, _ := json.Marshal(u)
	for _, banned := range []string{"lastEditedBy", "last_edited_by", "deletedBy", "deleteReason"} {
		if strings.Contains(string(b), banned) {
			t.Errorf("public JSON leaks %s: %s", banned, b)
		}
	}
	if !strings.Contains(string(b), `"originalPrice":20`) || !strings.Contains(string(b), `"editCount":3`) {
		t.Errorf("public JSON lacks the history: %s", b)
	}
}

func TestBulkEntry(t *testing.T) {
	e := newAuditEnv(t)
	corn, rice, okra := e.mkCrop("Corn"), e.mkCrop("Rice"), e.mkCrop("Okra")
	e.seedPrices(corn, region, "kg", 2, 20, 25, 30)
	today := time.Now().UTC().Format("2006-01-02")
	run := func(u *models.User, items ...models.BulkPriceItem) ([]models.BulkPriceResult, error) {
		return e.price.CreatePriceRecordsBulk(e.ctx, u.ID.Hex(), models.BulkPriceRequest{RecordedAt: today, MarketLocation: "Valencia Market", Source: "DA", Items: items})
	}
	item := func(c *models.Crop, price float64) models.BulkPriceItem {
		return models.BulkPriceItem{CropID: c.ID.Hex(), Unit: "kg", Price: price}
	}
	count := func() int64 {
		n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{"market_location": "Valencia Market"})
		return n
	}

	// Mixed request: valid rows saved, the broken ones reported by index.
	res, err := run(e.staffA, item(corn, 26), item(rice, 48), models.BulkPriceItem{CropID: okra.ID.Hex(), Unit: "furlong", Price: 5},
		item(corn, 27) /* same crop and unit twice */, item(okra, 0), item(corn, 900) /* outlier, but listed twice too */)
	if err != nil {
		t.Fatal(err)
	}
	st := func(i int) string { return res[i].Status }
	if st(0) != models.BulkSaved || st(1) != models.BulkSaved || st(2) != models.BulkError || st(3) != models.BulkError || st(4) != models.BulkError || st(5) != models.BulkError {
		t.Fatalf("statuses: %+v", res)
	}
	for i, r := range res {
		if r.Index != i {
			t.Errorf("result %d has index %d", i, r.Index)
		}
	}
	if !strings.Contains(res[3].Error, "twice") || count() != 2 {
		t.Errorf("duplicate in request: %+v, saved %d", res[3], count())
	}
	if p, _ := e.price.priceRepo.FindByID(e.ctx, mustOID(t, res[0].ID)); p.TenantID != e.tenantA.ID || p.Region != region || p.MarketLocation != "Valencia Market" || p.Source != "DA" || p.RecordedBy != e.staffA.ID {
		t.Errorf("saved record: %+v", p)
	}
	if lp, err := e.price.GetLatestPrice(e.ctx, PriceQuery{CropID: rice.ID.Hex()}); err != nil || lp.Price != 48 {
		t.Errorf("latest price after bulk (cache cleared?): %+v %v", lp, err)
	}
	if n := e.count(models.AuditPriceRecord, models.AuditOutcomeSuccess); n != 2 {
		t.Errorf("audit entries = %d, want one per saved record", n)
	}

	// Re-sending the survey: duplicates need a confirm, outliers need a confirm, and the confirm flags work.
	res, _ = run(e.staffA, item(corn, 26))
	if res[0].Status != models.BulkConfirm || len(res[0].Reasons) != 1 || res[0].Reasons[0] != "duplicate" || count() != 2 {
		t.Errorf("duplicate row: %+v (saved %d)", res[0], count())
	}
	e.seedPrices(okra, region, "kg", 1, 10, 11, 12)
	res, _ = run(e.staffA, item(okra, 800))
	if res[0].Status != models.BulkConfirm || res[0].Reasons[0] != "outlier" || res[0].Median != 11 || count() != 2 {
		t.Errorf("outlier row: %+v", res[0])
	}
	res, _ = run(e.staffA, models.BulkPriceItem{CropID: okra.ID.Hex(), Unit: "kg", Price: 800, ConfirmOutlier: true})
	if res[0].Status != models.BulkSaved || count() != 3 {
		t.Errorf("confirmed outlier: %+v", res[0])
	}
	if p, _ := e.price.priceRepo.FindByID(e.ctx, mustOID(t, res[0].ID)); !p.OutlierConfirmed {
		t.Error("confirmed outlier not flagged")
	}
	res, _ = run(e.staffA, models.BulkPriceItem{CropID: corn.ID.Hex(), Unit: "kg", Price: 26, ConfirmDuplicate: true})
	if res[0].Status != models.BulkSaved || count() != 4 {
		t.Errorf("confirmed duplicate: %+v", res[0])
	}
	// Both reasons at once are reported together; each flag clears only its own reason.
	e.seedPrices(rice, region, "kg", 1, 40, 41, 42)
	res, _ = run(e.staffA, item(rice, 900))
	if len(res[0].Reasons) != 2 {
		t.Errorf("duplicate and outlier together: %+v", res[0])
	}
	res, _ = run(e.staffA, models.BulkPriceItem{CropID: rice.ID.Hex(), Unit: "kg", Price: 900, ConfirmOutlier: true})
	if res[0].Status != models.BulkConfirm || len(res[0].Reasons) != 1 || res[0].Reasons[0] != "duplicate" {
		t.Errorf("only the outlier was confirmed: %+v", res[0])
	}

	// Request-level rules.
	if _, err := run(e.staffA); err == nil {
		t.Error("empty request accepted")
	}
	many := make([]models.BulkPriceItem, maxBulkItems+1)
	for i := range many {
		many[i] = item(corn, 25)
	}
	if _, err := run(e.staffA, many...); err == nil {
		t.Error("over the cap accepted")
	}
	if _, err := e.price.CreatePriceRecordsBulk(e.ctx, e.staffA.ID.Hex(), models.BulkPriceRequest{Items: []models.BulkPriceItem{item(corn, 25)}}); err == nil {
		t.Error("missing market accepted")
	}
	if _, err := e.price.CreatePriceRecordsBulk(e.ctx, e.staffA.ID.Hex(), models.BulkPriceRequest{MarketLocation: "M", RecordedAt: time.Now().AddDate(0, 0, 9).Format("2006-01-02"), Items: []models.BulkPriceItem{item(corn, 25)}}); err == nil {
		t.Error("future date accepted")
	}
}

func TestBulkEntryAuthorization(t *testing.T) {
	e := newAuditEnv(t)
	corn := e.mkCrop("Corn")
	req := models.BulkPriceRequest{MarketLocation: "M", Items: []models.BulkPriceItem{{CropID: corn.ID.Hex(), Unit: "kg", Price: 25}}}
	noPerm := e.staffWith(e.tenantA, "np@x.com", models.PermAuditView)
	for _, u := range []*models.User{noPerm, e.noRegion, e.farmerA, e.super} {
		_, err := e.price.CreatePriceRecordsBulk(e.ctx, u.ID.Hex(), req)
		e.wantForbidden(u.Email, err)
	}
	if e.count(models.AuditPriceRecord, models.AuditOutcomeDenied) != 2 {
		t.Errorf("denied attempts logged = %d, want 2 (staff without permission, tenantless staff)", e.count(models.AuditPriceRecord, models.AuditOutcomeDenied))
	}
	if n, _ := e.db.Collection("market_prices").CountDocuments(e.ctx, bson.M{}); n != 0 {
		t.Errorf("%d records saved by refused callers", n)
	}
	// The tenant and region come from the stored recorder, not from the request.
	res, err := e.price.CreatePriceRecordsBulk(e.ctx, e.staffB.ID.Hex(), req)
	if err != nil || res[0].Status != models.BulkSaved {
		t.Fatal(res, err)
	}
	if p, _ := e.price.priceRepo.FindByID(e.ctx, mustOID(t, res[0].ID)); p.TenantID != e.tenantB.ID {
		t.Errorf("filed under %v", p.TenantID)
	}
}
