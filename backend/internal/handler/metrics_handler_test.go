package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/metrics"
)

func getMetrics(t *testing.T, token, auth string) *httptest.ResponseRecorder {
	t.Helper()
	reg := metrics.New()
	reg.Observe("GET", "/api/health", 200, time.Millisecond)
	req := httptest.NewRequest("GET", "/api/internal/metrics", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	NewMetricsHandler(reg, token).Serve(rec, req)
	return rec
}

func TestMetricsAreOffWithoutAToken(t *testing.T) {
	if rec := getMetrics(t, "", "Bearer anything"); rec.Code != http.StatusNotFound {
		t.Errorf("unset token: %d, want 404", rec.Code)
	}
}

func TestMetricsNeedTheRightBearerToken(t *testing.T) {
	const tok = "metrics-token-metrics-token-1234567"
	for name, auth := range map[string]string{"none": "", "wrong": "Bearer nope", "no scheme": tok, "prefix only": "Bearer " + tok[:10], "longer": "Bearer " + tok + "x"} {
		if rec := getMetrics(t, tok, auth); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, rec.Code)
		}
	}
	rec := getMetrics(t, tok, "Bearer "+tok)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `route="/api/health"`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("right token: %d %q", rec.Code, rec.Body.String())
	}
}
