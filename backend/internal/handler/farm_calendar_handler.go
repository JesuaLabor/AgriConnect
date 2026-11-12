package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// FarmCalendarHandler serves a farmer's private calendar (GET/POST /api/farm-calendar/activities, PUT/DELETE .../{id}, POST .../{id}/done).
type FarmCalendarHandler struct {
	svc *service.FarmCalendarService
}

func NewFarmCalendarHandler(svc *service.FarmCalendarService) *FarmCalendarHandler {
	return &FarmCalendarHandler{svc: svc}
}

// fail answers an error: a missing activity is 404, a refused value or bad date range is 400 (with its reason), anything else is a server fault.
func (h *FarmCalendarHandler) fail(w http.ResponseWriter, err error) {
	var bad service.ActivityInvalid
	switch {
	case errors.Is(err, service.ErrActivityNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrBadFinancialRange):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
	default:
		writeError(w, http.StatusInternalServerError, "failed to process the calendar request")
	}
}

func (h *FarmCalendarHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.svc.List(r.Context(), middleware.GetUserID(r.Context()), q.Get("startDate"), q.Get("endDate"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *FarmCalendarHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req models.FarmActivityRequest
	if !decodeBody(w, r, &req) {
		return
	}
	a, err := h.svc.Create(r.Context(), middleware.GetUserID(r.Context()), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (h *FarmCalendarHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req models.FarmActivityRequest
	if !decodeBody(w, r, &req) {
		return
	}
	a, err := h.svc.Update(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *FarmCalendarHandler) SetDone(w http.ResponseWriter, r *http.Request) {
	var req models.FarmActivityDoneRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Done == nil {
		writeError(w, http.StatusBadRequest, "done must be true or false")
		return
	}
	a, err := h.svc.SetDone(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"), *req.Done)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *FarmCalendarHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id")); err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "activity deleted"})
}
