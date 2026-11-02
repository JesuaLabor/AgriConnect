package handler

import (
	"net/http"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privacy"
	"github.com/agriconnect/backend/internal/service"
)

var errPrivacyRequired = "you must read and accept the privacy notice"

// consentCtx returns ctx carrying the consent given on a sign-up or invitation form (version, time and address are the server's).
func consentCtx(r *http.Request) *http.Request {
	c := models.PrivacyConsent{Version: models.PrivacyCurrent, At: time.Now(), IP: models.AuditMetaFrom(r.Context()).IP}
	return r.WithContext(service.WithPrivacyConsent(r.Context(), c))
}

// PrivacyNotice handles GET /api/privacy: the current notice text and its version (public).
func (h *AuthHandler) PrivacyNotice(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]interface{}{"version": models.PrivacyCurrent, "text": privacy.Text()})
}

// AcceptPrivacy handles POST /api/privacy/accept: the signed-in person accepts the current notice.
func (h *AuthHandler) AcceptPrivacy(w http.ResponseWriter, r *http.Request) {
	id := middleware.GetUserID(r.Context())
	if err := h.authService.AcceptPrivacy(r.Context(), id, models.AuditMetaFrom(r.Context()).IP); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	middleware.Forget(id)
	writeJSON(w, http.StatusOK, map[string]string{"message": "accepted"})
}
