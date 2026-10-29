package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// PriceWatchHandler serves a member's price alerts.
type PriceWatchHandler struct {
	svc *service.PriceAlertService
}

// NewPriceWatchHandler creates a PriceWatchHandler.
func NewPriceWatchHandler(svc *service.PriceAlertService) *PriceWatchHandler {
	return &PriceWatchHandler{svc: svc}
}

func writeWatchError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	case errors.Is(err, repository.ErrWatchNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, repository.ErrDuplicateWatch):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// List handles GET /api/price-watches.
func (h *PriceWatchHandler) List(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.svc.List(r.Context(), id)
	if err != nil {
		writeWatchError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Create handles POST /api/price-watches.
func (h *PriceWatchHandler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.CreatePriceWatchRequest
	if !decode(w, r, &req) {
		return
	}
	v, err := h.svc.Follow(r.Context(), id, req)
	if err != nil {
		writeWatchError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

// Update handles PUT /api/price-watches/{id}.
func (h *PriceWatchHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.UpdatePriceWatchRequest
	if !decode(w, r, &req) {
		return
	}
	if err := h.svc.Update(r.Context(), id, chi.URLParam(r, "id"), req); err != nil {
		writeWatchError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Delete handles DELETE /api/price-watches/{id}.
func (h *PriceWatchHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.svc.Unfollow(r.Context(), id, chi.URLParam(r, "id")); err != nil {
		writeWatchError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
