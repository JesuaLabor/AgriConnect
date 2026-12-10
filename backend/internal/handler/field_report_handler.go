package handler

import (
	"errors"
	"net/http"
	"strings"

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
	err := h.svc.Analyze(r.Context(), middleware.GetUserID(r.Context()), req)
	switch {
	case errors.Is(err, fieldreport.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), fieldreport.ErrInvalid.Error()+": "))
	case errors.Is(err, service.ErrFieldReportNotReady):
		writeError(w, http.StatusNotImplemented, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "failed to process the field report request")
	}
}
