package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
)

// AuditHandler serves the read-only audit trail.
type AuditHandler struct {
	auditService *service.AuditService
}

// NewAuditHandler creates a new AuditHandler.
func NewAuditHandler(auditService *service.AuditService) *AuditHandler {
	return &AuditHandler{auditService: auditService}
}

// ListAuditLogs handles GET /api/audit-logs (LGU staff and Super Admin).
func (h *AuditHandler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	qp := r.URL.Query()
	limit, _ := strconv.Atoi(qp.Get("limit"))
	page, err := h.auditService.List(r.Context(), userID, models.AuditQuery{
		Action:       qp.Get("action"),
		ActorID:      qp.Get("actorId"),
		Role:         qp.Get("role"),
		Outcome:      qp.Get("outcome"),
		From:         qp.Get("from"),
		To:           qp.Get("to"),
		Q:            qp.Get("q"),
		Municipality: qp.Get("municipality"),
		TenantID:     qp.Get("tenantId"),
		Limit:        limit,
		Cursor:       qp.Get("cursor"),
	})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrAuditForbidden) {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, page)
}

// ExportAuditLogs handles GET /api/audit-logs/export: the same visibility and filters as the list, as a CSV download for
// a required date range. Everything that can be refused is checked before the first byte is written.
func (h *AuditHandler) ExportAuditLogs(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	qp := r.URL.Query()
	exp, err := h.auditService.PrepareExport(r.Context(), userID, models.AuditQuery{
		Action: qp.Get("action"), ActorID: qp.Get("actorId"), Role: qp.Get("role"), Outcome: qp.Get("outcome"),
		From: qp.Get("from"), To: qp.Get("to"), Q: qp.Get("q"), Municipality: qp.Get("municipality"), TenantID: qp.Get("tenantId"),
	})
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrAuditForbidden) {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(exp.Filename, `"`, "")+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Export-Rows", strconv.Itoa(exp.Rows))
	w.Header().Set("X-Export-Truncated", strconv.FormatBool(exp.Truncated))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, X-Export-Rows, X-Export-Truncated")
	// Headers are sent now; a failure from here on can only cut the file short (the audit entry then says failed).
	_ = exp.Write(r.Context(), w)
}
