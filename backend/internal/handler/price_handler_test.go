package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/service"
)

// An unconfirmed outlier is a 409 with the numbers a client needs to ask for confirmation.
func TestWritePriceErrorOutlier(t *testing.T) {
	rec := httptest.NewRecorder()
	writePriceError(rec, fmt.Errorf("wrapped: %w", &service.OutlierError{Price: 900, Median: 25, Count: 12, Unit: "kg"}))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", rec.Code)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "price_outlier" || body["median"] != 25.0 || body["count"] != 12.0 || body["unit"] != "kg" || body["error"] == "" {
		t.Errorf("body: %v", body)
	}
}

func TestWritePriceErrorOthers(t *testing.T) {
	for err, want := range map[error]int{
		service.ErrPriceNotFound:              http.StatusNotFound,
		fmt.Errorf("price must be positive"):  http.StatusBadRequest,
		fmt.Errorf("unauthorized to do that"): http.StatusForbidden,
	} {
		rec := httptest.NewRecorder()
		writePriceError(rec, err)
		if rec.Code != want {
			t.Errorf("%v: %d, want %d", err, rec.Code, want)
		}
	}
}
