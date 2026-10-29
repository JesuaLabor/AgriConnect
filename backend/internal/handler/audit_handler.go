package handler

import (
	"errors"
	"net/http"
	"strconv"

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
