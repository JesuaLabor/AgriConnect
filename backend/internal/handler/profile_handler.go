package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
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
	case errors.Is(err, repository.ErrReportNotFound):
		writeError(w, http.StatusNotFound, "report not found")
	case errors.Is(err, service.ErrSocialOff):
		writeError(w, http.StatusServiceUnavailable, err.Error())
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

// Offers handles GET /api/community/profiles/{id}/offers.
func (h *ProfileHandler) Offers(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	offers, err := h.profiles.Offers(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, offers)
}

// Follow handles POST /api/community/profiles/{id}/follow.
func (h *ProfileHandler) Follow(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	p, err := h.profiles.Follow(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Unfollow handles DELETE /api/community/profiles/{id}/follow.
func (h *ProfileHandler) Unfollow(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	p, err := h.profiles.Unfollow(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Block handles POST /api/community/blocks/{id}.
func (h *ProfileHandler) Block(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.profiles.Block(r.Context(), id, chi.URLParam(r, "id")); err != nil {
		writeProfileError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Unblock handles DELETE /api/community/blocks/{id}.
func (h *ProfileHandler) Unblock(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.profiles.Unblock(r.Context(), id, chi.URLParam(r, "id")); err != nil {
		writeProfileError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Blocked handles GET /api/community/blocks.
func (h *ProfileHandler) Blocked(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.profiles.Blocked(r.Context(), id)
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Search handles GET /api/community/people?q=.
func (h *ProfileHandler) Search(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.profiles.Search(r.Context(), id, r.URL.Query().Get("q"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Report handles POST /api/community/reports.
func (h *ProfileHandler) Report(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.CreateReportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.profiles.Report(r.Context(), id, req); err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "Thank you. The platform team will look at it."})
}

// ListReports handles GET /api/platform/reports?status=.
func (h *ProfileHandler) ListReports(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.profiles.Reports(r.Context(), id, r.URL.Query().Get("status"))
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// ResolveReport handles PUT /api/platform/reports/{id}/resolve.
func (h *ProfileHandler) ResolveReport(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.ResolveReportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rep, err := h.profiles.ResolveReport(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
