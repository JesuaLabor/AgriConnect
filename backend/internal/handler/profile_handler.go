package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// ProfileHandler serves the community profile pages.
type ProfileHandler struct{ profiles *service.ProfileService }

// NewProfileHandler creates a ProfileHandler.
func NewProfileHandler(p *service.ProfileService) *ProfileHandler {
	return &ProfileHandler{profiles: p}
}

func writeProfileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrProfileNotFound):
		writeError(w, http.StatusNotFound, "profile not found")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// Get handles GET /api/community/profiles/{id} ("me" for your own).
func (h *ProfileHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	p, err := h.profiles.Get(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Posts handles GET /api/community/profiles/{id}/posts?before=&limit=.
func (h *ProfileHandler) Posts(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	posts, err := h.profiles.Posts(r.Context(), id, chi.URLParam(r, "id"), r.URL.Query().Get("before"), limit)
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, posts)
}

// UpdateMine handles PUT /api/community/profiles/me.
func (h *ProfileHandler) UpdateMine(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.UpdatePublicProfileRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	p, err := h.profiles.Update(r.Context(), id, req)
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
