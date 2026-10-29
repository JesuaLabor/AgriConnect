package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// CropHandler serves the crop catalog, crop requests and unmatched-name assignment.
type CropHandler struct {
	svc *service.CropService
}

// NewCropHandler creates a CropHandler.
func NewCropHandler(svc *service.CropService) *CropHandler { return &CropHandler{svc: svc} }

func writeCropError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	case errors.Is(err, repository.ErrCropNotFound), errors.Is(err, repository.ErrCropRequestNotFound), errors.Is(err, repository.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, repository.ErrDuplicateCrop), errors.Is(err, service.ErrCropExists),
		errors.Is(err, repository.ErrDuplicateCropRequest), errors.Is(err, repository.ErrCropRequestDecided):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrCropRequestLimit):
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

func cropFilter(r *http.Request) models.CropFilter {
	q := r.URL.Query()
	return models.CropFilter{Q: q.Get("q"), Category: models.CropCategory(q.Get("category"))}
}

// ListActive handles GET /api/crops (public): the crops anyone can pick, plus the category list.
func (h *CropHandler) ListActive(w http.ResponseWriter, r *http.Request) {
	crops, err := h.svc.ListActive(r.Context(), cropFilter(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch crops")
		return
	}
	writeJSON(w, http.StatusOK, crops)
}

// ListAll handles GET /api/platform/crops.
func (h *CropHandler) ListAll(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	crops, err := h.svc.ListAll(r.Context(), id, cropFilter(r))
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, crops)
}

// Create handles POST /api/platform/crops.
func (h *CropHandler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var in models.CropInput
	if !decode(w, r, &in) {
		return
	}
	c, err := h.svc.CreateCrop(r.Context(), id, in)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// Update handles PUT /api/platform/crops/{id}.
func (h *CropHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var in models.CropInput
	if !decode(w, r, &in) {
		return
	}
	c, err := h.svc.UpdateCrop(r.Context(), id, chi.URLParam(r, "id"), in)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// Retire handles PUT /api/platform/crops/{id}/retire.
func (h *CropHandler) Retire(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	c, err := h.svc.RetireCrop(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// Reactivate handles PUT /api/platform/crops/{id}/reactivate.
func (h *CropHandler) Reactivate(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	c, err := h.svc.ReactivateCrop(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ListUnmatched handles GET /api/platform/crops/unmatched.
func (h *CropHandler) ListUnmatched(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	names, err := h.svc.ListUnmatched(r.Context(), id)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, names)
}

// AssignUnmatched handles POST /api/platform/crops/unmatched/assign.
func (h *CropHandler) AssignUnmatched(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.AssignUnmatchedRequest
	if !decode(w, r, &req) {
		return
	}
	n, err := h.svc.AssignUnmatched(r.Context(), id, req)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"updated": n})
}

// CreateRequest handles POST /api/crop-requests.
func (h *CropHandler) CreateRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.CreateCropRequestRequest
	if !decode(w, r, &req) {
		return
	}
	cr, err := h.svc.CreateRequest(r.Context(), id, req)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, cr)
}

// ListRequests handles GET /api/crop-requests.
func (h *CropHandler) ListRequests(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.svc.ListRequests(r.Context(), id, r.URL.Query().Get("status"))
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// PendingCount handles GET /api/crop-requests/pending-count.
func (h *CropHandler) PendingCount(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	n, err := h.svc.PendingRequestCount(r.Context(), id)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": n})
}

// Approve handles PUT /api/crop-requests/{id}/approve.
func (h *CropHandler) Approve(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.ApproveCropRequestRequest
	if !decode(w, r, &req) {
		return
	}
	cr, err := h.svc.ApproveRequest(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cr)
}

// Reject handles PUT /api/crop-requests/{id}/reject.
func (h *CropHandler) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.RejectCropRequestRequest
	if !decode(w, r, &req) {
		return
	}
	cr, err := h.svc.RejectRequest(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeCropError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cr)
}
