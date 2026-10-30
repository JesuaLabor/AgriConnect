package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// GuideHandler serves the Learn & Field Guides.
type GuideHandler struct{ guides *service.GuideService }

// NewGuideHandler creates a GuideHandler.
func NewGuideHandler(g *service.GuideService) *GuideHandler { return &GuideHandler{guides: g} }

func writeGuideError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrGuideNotFound):
		writeError(w, http.StatusNotFound, "guide not found")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// List handles GET /api/guides.
func (h *GuideHandler) List(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.guides.List(r.Context(), id)
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Get handles GET /api/guides/{id}.
func (h *GuideHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	g, err := h.guides.Get(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// Create handles POST /api/guides.
func (h *GuideHandler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.GuideRequest
	if !decode(w, r, &req) {
		return
	}
	g, err := h.guides.Create(r.Context(), id, req)
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

// Update handles PUT /api/guides/{id}.
func (h *GuideHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.GuideRequest
	if !decode(w, r, &req) {
		return
	}
	g, err := h.guides.Update(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// Publish handles POST /api/guides/{id}/publish.
func (h *GuideHandler) Publish(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	g, err := h.guides.Publish(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// Archive handles POST /api/guides/{id}/archive.
func (h *GuideHandler) Archive(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	g, err := h.guides.Archive(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeGuideError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}
