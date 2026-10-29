package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
)

// PlaceHandler serves the Platform Admin's settling of places that could not be matched to the PSGC.
type PlaceHandler struct {
	svc *service.PlaceService
}

// NewPlaceHandler creates a PlaceHandler.
func NewPlaceHandler(svc *service.PlaceService) *PlaceHandler { return &PlaceHandler{svc: svc} }

func writePlaceError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// ListUnmatched handles GET /api/platform/places/unmatched.
func (h *PlaceHandler) ListUnmatched(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.svc.ListUnmatched(r.Context(), id)
	if err != nil {
		writePlaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Assign handles POST /api/platform/places/assign.
func (h *PlaceHandler) Assign(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.AssignPlaceRequest
	if !decode(w, r, &req) {
		return
	}
	n, err := h.svc.AssignPlace(r.Context(), id, req)
	if err != nil {
		writePlaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"updated": n})
}
