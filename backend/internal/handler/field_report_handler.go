package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
)

// FieldReportHandler serves a farmer's field report (POST /api/field-report/analyze).
type FieldReportHandler struct {
	svc *service.FieldReportService
}

func NewFieldReportHandler(svc *service.FieldReportService) *FieldReportHandler {
	return &FieldReportHandler{svc: svc}
}

// Analyze answers 400 with the reason for a refused outline. Nothing about the outline is logged or echoed.
func (h *FieldReportHandler) Analyze(w http.ResponseWriter, r *http.Request) {
	var req models.FieldReportRequest
	if !decodeBody(w, r, &req) {
		return
	}
	// an analysis outlasts the server's ordinary write timeout
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(h.svc.Timeout() + 30*time.Second))
	resp, err := h.svc.Analyze(r.Context(), middleware.GetUserID(r.Context()), req)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, resp)
	case errors.Is(err, fieldreport.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), fieldreport.ErrInvalid.Error()+": "))
	case errors.Is(err, service.ErrFieldReportOff):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, service.ErrFieldReportBusy):
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrFieldReportTooMany):
		w.Header().Set("Retry-After", "3600") // the longest wait: the window's start is not known
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrFieldReportOverloaded):
		w.Header().Set("Retry-After", "30")
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, fieldreport.ErrImagery):
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusServiceUnavailable, "The satellite photos are not reachable right now. Try again in a few minutes.")
	case r.Context().Err() != nil:
		// the farmer left: nobody is reading the answer
	default:
		writeError(w, http.StatusInternalServerError, "failed to process the field report request")
	}
}
