package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/service"
)

type AnalyticsHandler struct {
	analyticsService *service.AnalyticsService
}

func NewAnalyticsHandler(analyticsService *service.AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{analyticsService: analyticsService}
}

// GetLGUDashboard handles GET /api/lgu/dashboard.
func (h *AnalyticsHandler) GetLGUDashboard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	region := q.Get("region")                 // a region's name or code
	municipality := q.Get("municipalityCode") // a PSGC city or municipality code
	startDate := q.Get("startDate")
	endDate := q.Get("endDate")

	summary, err := h.analyticsService.GetLGUDashboardSummary(r.Context(), middleware.GetUserID(r.Context()), region, q.Get("regionCode"), municipality, startDate, endDate)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "unauthorized to view this dashboard")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to compute LGU dashboard metrics")
		return
	}

	writeJSON(w, http.StatusOK, summary)
}
