package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
)

// A history answer is never unbounded: past the cap the NEWEST records stay, and the answer is still oldest-first.
func TestPriceHistoryIsCappedToTheNewest(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewPriceRepository(testdb.New(t))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	n := repository.MaxPriceRows + 5
	rows := make([]*models.MarketPrice, n)
	for i := range rows {
		rows[i] = &models.MarketPrice{CropName: "Rice", Unit: "kg", Price: float64(i), TenantID: tenA, RecordedAt: base.Add(time.Duration(i) * time.Hour)}
	}
	if err := repo.CreateMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	got, err := repo.ListPriceHistory(ctx, repository.PriceFilter{})
	if err != nil || len(got) != repository.MaxPriceRows {
		t.Fatalf("cap: %d rows, %v", len(got), err)
	}
	if got[0].Price != 5 || got[len(got)-1].Price != float64(n-1) {
		t.Errorf("kept the wrong end: first %v last %v", got[0].Price, got[len(got)-1].Price)
	}
	for i := 1; i < len(got); i++ {
		if got[i].RecordedAt.Before(got[i-1].RecordedAt) {
			t.Fatal("not oldest-first")
		}
	}
	few, _ := repo.ListPriceHistory(ctx, repository.PriceFilter{Limit: 3})
	if len(few) != 3 || few[2].Price != float64(n-1) || few[0].Price != float64(n-3) {
		t.Errorf("limit 3: %+v", few)
	}
	if big, _ := repo.ListPriceHistory(ctx, repository.PriceFilter{Limit: 1 << 30}); len(big) != repository.MaxPriceRows {
		t.Errorf("a huge limit passed the cap: %d", len(big))
	}
}
