package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// FarmHandler serves a farmer's own marked farms (/api/farms). The outline is never logged and never echoed in an error.
type FarmHandler struct {
	svc *service.FarmService
}

func NewFarmHandler(svc *service.FarmService) *FarmHandler { return &FarmHandler{svc: svc} }

// fail answers an error: a refused value is 400 with its reason, a missing farm (or another farmer's) 404, a farm in the wrong status 409,
// a limit 429, a farmer without an active municipality 403, anything else a server fault.
func (h *FarmHandler) fail(w http.ResponseWriter, err error) {
	var bad service.FarmInvalid
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
	case errors.Is(err, service.ErrFarmNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrFarmChanged):
		writeError(w, http.StatusConflict, "this farm is with your municipality's team or was just decided, so it cannot be changed this way")
	case errors.Is(err, service.ErrFarmTooManySubmits):
		w.Header().Set("Retry-After", "86400")
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "you do not have permission to verify farm locations")
	case errors.Is(err, service.ErrFarmNoMunicipality), errors.Is(err, service.ErrMunicipalityInactive):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "failed to process the farm request")
	}
}

func (h *FarmHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.List(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *FarmHandler) Get(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Get(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.FarmRequest
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Create(r.Context(), middleware.GetUserID(r.Context()), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (h *FarmHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req models.FarmRequest
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Update(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id")); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *FarmHandler) Submit(w http.ResponseWriter, r *http.Request) {
	var req models.FarmSubmitRequest
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Submit(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// The municipality team's side (routes under /api/lgu/farms).

func (h *FarmHandler) TeamList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := h.svc.TeamList(r.Context(), middleware.GetUserID(r.Context()), service.FarmListQuery{Status: q.Get("status"), BarangayCode: q.Get("barangayCode"), Before: q.Get("before"), Limit: limit})
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *FarmHandler) PendingCount(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.PendingCount(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"pending": n})
}

func (h *FarmHandler) TeamGet(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.TeamGet(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Verify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int    `json:"version"`
		Visited string `json:"visited"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Verify(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req.Version, req.Visited)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Reject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Reject(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req.Version, req.Reason)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	f, err := h.svc.Revoke(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req.Version, req.Reason)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (h *FarmHandler) Stats(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.TeamStats(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *FarmHandler) Export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data, name, ctype, err := h.svc.ExportFarms(r.Context(), middleware.GetUserID(r.Context()), q.Get("format"), q.Get("status"))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	// #nosec G705 -- the bytes are a CSV or GeoJSON this API built itself from stored fields (formula-safe, never HTML), served with a fixed data type and an attachment disposition
	_, _ = w.Write(data)
}
