package middleware

import (
	"net/http"

	"github.com/agriconnect/backend/internal/models"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// AuditMeta stores the client IP, user agent and request ID in the context for the audit trail.
// Register it after chi's RequestID and ClientIP.
func AuditMeta(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := hostOf(r.RemoteAddr) // ClientIP leaves a bare address, v4 or v6
		ctx := models.WithAuditMeta(r.Context(), models.AuditMeta{
			IP:        ip,
			UserAgent: r.UserAgent(),
			RequestID: chimiddleware.GetReqID(r.Context()),
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
