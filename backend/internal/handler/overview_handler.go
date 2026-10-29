package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/service"
)

// OverviewHandler serves the Platform Admin's overview.
type OverviewHandler struct {
	svc *service.OverviewService
}

// NewOverviewHandler creates an OverviewHandler.
func NewOverviewHandler(svc *service.OverviewService) *OverviewHandler {
	return &OverviewHandler{svc: svc}
}

// Get handles GET /api/platform/overview.
func (h *OverviewHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	o, err := h.svc.Overview(r.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "unauthorized to perform this action")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to build the overview")
		return
	}
	writeJSON(w, http.StatusOK, o)
}
