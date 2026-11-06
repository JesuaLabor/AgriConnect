package handler

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/agriconnect/backend/internal/metrics"
)

// MetricsHandler serves the request and runtime numbers (internal/metrics) to a dashboard or a load test. The route answers 404 unless
// METRICS_TOKEN is set (like the jobs route), and 401 without the right bearer token, compared in constant time. The numbers carry route
// patterns and counts only: no ids, no addresses, nothing about a person.
type MetricsHandler struct {
	token []byte
	reg   *metrics.Registry
}

// NewMetricsHandler creates the handler; an empty token disables it.
func NewMetricsHandler(reg *metrics.Registry, token string) *MetricsHandler {
	return &MetricsHandler{token: []byte(token), reg: reg}
}

// Serve handles GET /api/internal/metrics.
func (h *MetricsHandler) Serve(w http.ResponseWriter, r *http.Request) {
	if len(h.token) == 0 {
		http.NotFound(w, r)
		return
	}
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), h.token) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	h.reg.Write(w)
}
