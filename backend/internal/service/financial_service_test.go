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

func finReq() models.CreateFinancialEntryRequest {
	return models.CreateFinancialEntryRequest{Type: models.TypeExpense, Category: models.CategoryFertilizer, Title: "Bought 3 bags", Amount: 4800, Date: time.Now().Format("2006-01-02")}
}

// Every rule of a new record, one at a time: a bad request is refused with its reason and nothing is stored.
func TestFinancialEntryRules(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewFinancialService(repository.NewFinancialRepository(e.db))
	farmer := bson.NewObjectID().Hex()
	tomorrow := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	cases := []struct {
		name string
		mod  func(*models.CreateFinancialEntryRequest)
		want string
	}{
		{"type", func(r *models.CreateFinancialEntryRequest) { r.Type = "gift" }, "income or expense"},
		{"empty type", func(r *models.CreateFinancialEntryRequest) { r.Type = "" }, "income or expense"},
		{"unknown category", func(r *models.CreateFinancialEntryRequest) { r.Category = "Harvest Sale" }, "category"},
		{"sale as expense", func(r *models.CreateFinancialEntryRequest) { r.Category = models.CategoryProduceSale }, "does not fit"},
		{"fertilizer as income", func(r *models.CreateFinancialEntryRequest) { r.Type = models.TypeIncome }, "does not fit"},
		{"blank title", func(r *models.CreateFinancialEntryRequest) { r.Title = "   " }, "title is required"},
		{"long title", func(r *models.CreateFinancialEntryRequest) { r.Title = strings.Repeat("x", 121) }, "at most 120"},
		{"long notes", func(r *models.CreateFinancialEntryRequest) { r.Notes = strings.Repeat("x", 501) }, "at most 500"},
		{"long crop", func(r *models.CreateFinancialEntryRequest) { r.RelatedCrop = strings.Repeat("x", 81) }, "at most 80"},
		{"zero", func(r *models.CreateFinancialEntryRequest) { r.Amount = 0 }, "greater than zero"},
		{"negative", func(r *models.CreateFinancialEntryRequest) { r.Amount = -5 }, "greater than zero"},
		{"less than a centavo", func(r *models.CreateFinancialEntryRequest) { r.Amount = 0.001 }, "centavo"},
		{"huge", func(r *models.CreateFinancialEntryRequest) { r.Amount = 100_000_001 }, "at most"},
		{"bad date", func(r *models.CreateFinancialEntryRequest) { r.Date = "25/09/2026" }, "date must look like"},
		{"future date", func(r *models.CreateFinancialEntryRequest) { r.Date = tomorrow }, "future"},
	}
	for _, c := range cases {
		r := finReq()
		c.mod(&r)
		if _, err := svc.CreateEntry(e.ctx, farmer, r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error containing %q", c.name, err, c.want)
		}
	}
	if list, _ := svc.ListEntries(e.ctx, farmer, "", ""); len(list) != 0 {
		t.Errorf("%d refused records were stored", len(list))
	}

	// a good one is stored tidied: text trimmed, amount in whole centavos, "other" fits both sides
	r := finReq()
	r.Title, r.Notes, r.Amount = "  Bought 3 bags  ", "  14-14-14 ", 4800.456
	got, err := svc.CreateEntry(e.ctx, farmer, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Bought 3 bags" || got.Notes != "14-14-14" || got.Amount != 4800.46 {
		t.Errorf("stored %+v", got)
	}
	for _, typ := range []models.EntryType{models.TypeIncome, models.TypeExpense} {
		o := finReq()
		o.Type, o.Category = typ, models.CategoryOther
		if _, err := svc.CreateEntry(e.ctx, farmer, o); err != nil {
			t.Errorf("other as %s: %v", typ, err)
		}
	}
	// today in any time zone is fine
	r = finReq()
	r.Date = ""
	if _, err := svc.CreateEntry(e.ctx, farmer, r); err != nil {
		t.Errorf("no date means today: %v", err)
	}
}

// The summary adds the records of one farmer only, keeps centavos exact and lists the categories biggest first.
func TestFinancialSummaryIsExactAndOrdered(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewFinancialService(repository.NewFinancialRepository(e.db))
	farmer, other := bson.NewObjectID().Hex(), bson.NewObjectID().Hex()
	add := func(who string, typ models.EntryType, cat models.FinancialCategory, amount float64) {
		t.Helper()
		r := finReq()
		r.Type, r.Category, r.Amount = typ, cat, amount
		if _, err := svc.CreateEntry(e.ctx, who, r); err != nil {
			t.Fatal(err)
		}
	}
	add(farmer, models.TypeIncome, models.CategoryProduceSale, 0.1)
	add(farmer, models.TypeIncome, models.CategoryProduceSale, 0.2)
	add(farmer, models.TypeExpense, models.CategorySeeds, 0.05)
	add(farmer, models.TypeExpense, models.CategoryLabor, 5)
	add(other, models.TypeIncome, models.CategoryProduceSale, 999)
	sum, err := svc.GetSummary(e.ctx, farmer, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalIncome != 0.3 || sum.TotalExpense != 5.05 || sum.NetProfit != -4.75 {
		t.Errorf("totals %v / %v / %v (0.1 + 0.2 must be 0.3, another farmer's records must not count)", sum.TotalIncome, sum.TotalExpense, sum.NetProfit)
	}
	if len(sum.Breakdown) != 3 || sum.Breakdown[0].Category != models.CategoryLabor || sum.Breakdown[2].Category != models.CategorySeeds {
		t.Errorf("breakdown %+v, want labor first and seeds last", sum.Breakdown)
	}
}

// Newest date first; records of the same day with the one saved last on top.
func TestFinancialEntriesAreListedNewestFirst(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewFinancialService(repository.NewFinancialRepository(e.db))
	farmer := bson.NewObjectID().Hex()
	for _, c := range []struct{ title, date string }{{"old", "2026-01-05"}, {"first today", "2026-03-01"}, {"second today", "2026-03-01"}, {"third today", "2026-03-01"}} {
		r := finReq()
		r.Title, r.Date = c.title, c.date
		if _, err := svc.CreateEntry(e.ctx, farmer, r); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	list, err := svc.ListEntries(e.ctx, farmer, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range list {
		got = append(got, en.Title)
	}
	if strings.Join(got, ",") != "third today,second today,first today,old" {
		t.Errorf("order %v", got)
	}
}

// A range that is not a real date range is refused, never answered with the whole ledger.
func TestFinancialRangeMustBeReal(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewFinancialService(repository.NewFinancialRepository(e.db))
	farmer := bson.NewObjectID().Hex()
	for _, c := range [][2]string{{"2026-13-01", ""}, {"", "25/09/2026"}, {"yesterday", "2026-09-01"}, {"2026-09-10", "2026-09-01"}} {
		if _, err := svc.ListEntries(e.ctx, farmer, c[0], c[1]); !errors.Is(err, ErrBadFinancialRange) {
			t.Errorf("list %v: %v", c, err)
		}
		if _, err := svc.GetSummary(e.ctx, farmer, c[0], c[1]); !errors.Is(err, ErrBadFinancialRange) {
			t.Errorf("summary %v: %v", c, err)
		}
	}
	if _, err := svc.ListEntries(e.ctx, farmer, "2026-09-01", "2026-09-01"); err != nil {
		t.Errorf("a one-day range is fine: %v", err)
	}
}
