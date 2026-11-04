package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// AuthHandler handles authentication endpoints.
type AuthHandler struct {
	authService *service.AuthService
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(authService *service.AuthService) *AuthHandler {
	return &AuthHandler{authService: authService}
}

// Register handles POST /api/auth/register.
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}
	if !req.AcceptPrivacy {
		writeError(w, http.StatusBadRequest, errPrivacyRequired)
		return
	}
	r = consentCtx(r)

	resp, err := h.authService.Register(r.Context(), req)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrBadLocation) || errors.Is(err, service.ErrWeakPassword) {
			status = http.StatusBadRequest
		}
		switch err.Error() {
		case "email is required",
			"invalid email address",
			"invalid role",
			"first name and last name are required":
			status = http.StatusBadRequest
		case "staff accounts are created by your municipality's administrator":
			status = http.StatusForbidden
		case "email already registered":
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}

	deliver(w, r, resp)
	writeJSON(w, http.StatusCreated, resp)
}

// Login handles POST /api/auth/login.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}

	resp, err := h.authService.Login(r.Context(), req)
	if err != nil {
		var tooMany service.ErrTooManyAttempts
		if errors.As(err, &tooMany) {
			w.Header().Set("Retry-After", strconv.Itoa(int(tooMany.RetryAfter.Seconds())+1))
			writeError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		status := http.StatusInternalServerError
		switch err.Error() {
		case "email and password are required":
			status = http.StatusBadRequest
		case "invalid email or password":
			status = http.StatusUnauthorized
		default:
			// Account-state messages (pending, suspended, inactive subscription, invite not accepted).
			if strings.HasPrefix(err.Error(), "Your ") || strings.HasPrefix(err.Error(), "Please ") {
				status = http.StatusForbidden
			}
		}
		writeError(w, status, err.Error())
		return
	}

	deliver(w, r, resp)
	writeJSON(w, http.StatusOK, resp)
}

// AcceptInvite handles POST /api/auth/accept-invite: an invited person chooses their password.
func (h *AuthHandler) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req models.AcceptInviteRequest
	if !decodeBodyMax(w, r, &req, 1<<16) {
		return
	}
	if !req.AcceptPrivacy {
		writeError(w, http.StatusBadRequest, errPrivacyRequired)
		return
	}
	r = consentCtx(r)
	resp, err := h.authService.AcceptInvite(r.Context(), req.Token, req.Password)
	if err != nil {
		status := http.StatusBadRequest
		if strings.HasPrefix(err.Error(), "this invitation link") {
			status = http.StatusUnauthorized
		} else if strings.HasPrefix(err.Error(), "Your ") {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}
	deliver(w, r, resp)
	writeJSON(w, http.StatusOK, resp)
}

// ForgotPassword handles POST /api/auth/forgot-password.
// Always returns 200 OK with a generic message to prevent email enumeration.
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req models.ForgotPasswordRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}

	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}

	// Fire-and-forget style: errors are logged server-side but not exposed to the client.
	_ = h.authService.ForgotPassword(r.Context(), req.Email)

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "If an account exists for that email, a password reset link has been sent.",
	})
}

// ResetPassword handles POST /api/auth/reset-password.
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req models.ResetPasswordRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}

	if err := h.authService.ResetPassword(r.Context(), req.Token, req.NewPassword); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrWeakPassword) {
			status = http.StatusBadRequest
		}
		switch err.Error() {
		case "reset token is required":
			status = http.StatusBadRequest
		case "reset token is invalid or has expired":
			status = http.StatusUnauthorized
		}
		writeError(w, status, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "Your password has been reset successfully. You can now sign in with your new password.",
	})
}

// mfaError answers the errors of the two-step routes.
func mfaError(w http.ResponseWriter, err error) {
	var tooMany service.ErrTooManyAttempts
	switch {
	case errors.As(err, &tooMany):
		w.Header().Set("Retry-After", strconv.Itoa(int(tooMany.RetryAfter.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrMFAInvalid):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, service.ErrMFARequired):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrMFAUnavailable):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, repository.ErrMFAAlreadyOn):
		writeError(w, http.StatusConflict, err.Error())
	case strings.HasPrefix(err.Error(), "your sign-in expired"), err.Error() == "invalid or expired token", err.Error() == "current password is incorrect":
		writeError(w, http.StatusUnauthorized, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// MFAVerify handles POST /api/auth/mfa/verify: the second sign-in step.
func (h *AuthHandler) MFAVerify(w http.ResponseWriter, r *http.Request) {
	var req models.MFAVerifyRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}
	resp, err := h.authService.MFAVerify(r.Context(), req)
	if err != nil {
		mfaError(w, err)
		return
	}
	deliver(w, r, resp)
	writeJSON(w, http.StatusOK, resp)
}

// MFASetup handles POST /api/auth/mfa/setup.
func (h *AuthHandler) MFASetup(w http.ResponseWriter, r *http.Request) {
	out, err := h.authService.MFASetup(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// MFAEnable handles POST /api/auth/mfa/enable. When the caller had only an enrollment token, the answer also carries the new session.
func (h *AuthHandler) MFAEnable(w http.ResponseWriter, r *http.Request) {
	var req models.MFACodeRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}
	codes, user, err := h.authService.MFAEnable(r.Context(), middleware.GetUserID(r.Context()), req.Code)
	if err != nil {
		mfaError(w, err)
		return
	}
	out := models.MFAEnableResponse{RecoveryCodes: codes}
	if middleware.IsEnrollment(r.Context()) {
		if out.Session, err = h.authService.CompleteEnrollment(r.Context(), user); err != nil {
			mfaError(w, err)
			return
		}
		deliver(w, r, out.Session)
	}
	writeJSON(w, http.StatusOK, out)
}

// MFADisable handles POST /api/auth/mfa/disable (a normal session only).
func (h *AuthHandler) MFADisable(w http.ResponseWriter, r *http.Request) {
	if middleware.IsEnrollment(r.Context()) {
		writeError(w, http.StatusForbidden, "sign in first")
		return
	}
	var req models.MFACodeRequest
	if !decodeBodyMax(w, r, &req, 1<<14) {
		return
	}
	if err := h.authService.MFADisable(r.Context(), middleware.GetUserID(r.Context()), req); err != nil {
		mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "two-step sign-in turned off"})
}

// MFAStatus handles GET /api/auth/mfa/status.
func (h *AuthHandler) MFAStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.authService.MFAStatus(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// Refresh handles POST /api/auth/refresh: the refresh token (cookie, or body for the native app) buys a new access token.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req models.RefreshRequest
	if nativeClient(r) {
		_ = readJSON(r, w, &req, 1<<14) // the Android app sends the refresh token in the body; others send none
	}
	resp, err := h.authService.Refresh(r.Context(), presentedRefresh(r, req.RefreshToken))
	if err != nil {
		clearRefreshCookie(w, r)
		if errors.Is(err, service.ErrInvalidRefresh) {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not refresh the session")
		return
	}
	deliver(w, r, resp)
	writeJSON(w, http.StatusOK, resp)
}

// Logout handles POST /api/auth/logout: it ends the session named by the refresh token, and only that one.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req models.RefreshRequest
	if nativeClient(r) {
		_ = readJSON(r, w, &req, 1<<14) // the Android app sends the refresh token in the body; others send none
	}
	h.authService.Logout(r.Context(), presentedRefresh(r, req.RefreshToken))
	clearRefreshCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]string{"message": "signed out"})
}

// ListSessions handles GET /api/auth/sessions.
func (h *AuthHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	list, err := h.authService.ListSessions(r.Context(), middleware.GetUserID(r.Context()), middleware.GetSessionID(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list sessions")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// RevokeSession handles DELETE /api/auth/sessions/{id}.
func (h *AuthHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	err := h.authService.RevokeSession(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"))
	if errors.Is(err, service.ErrSessionNotOwned) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not sign that session out")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "signed out"})
}

// RevokeOtherSessions handles POST /api/auth/sessions/revoke-others.
func (h *AuthHandler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := h.authService.RevokeOtherSessions(r.Context(), middleware.GetUserID(r.Context()), middleware.GetSessionID(r.Context())); err != nil {
		writeError(w, http.StatusInternalServerError, "could not sign the other sessions out")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "signed out everywhere else"})
}

// invalidID matches the services' "invalid program ID: ..." answers for a malformed id taken from the URL.
var invalidID = regexp.MustCompile(`^invalid [a-z ]+ ID`)

// RequestDeletion handles POST /api/me/delete-request: the signed-in member asks for their account to be deleted.
func (h *AuthHandler) RequestDeletion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decodeBodyMax(w, r, &req, 1<<12) {
		return
	}
	if err := h.authService.RequestDeletion(r.Context(), middleware.GetUserID(r.Context()), req.Password); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrDeletionBlocked) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "your account is closed and will be deleted after 14 days unless you cancel"})
}

// CancelDeletion handles POST /api/auth/cancel-deletion: the e-mailed link reopens the account during the grace period.
func (h *AuthHandler) CancelDeletion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !decodeBodyMax(w, r, &req, 1<<12) {
		return
	}
	if err := h.authService.CancelDeletion(r.Context(), req.Token); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "your account is open again"})
}

// VerifyEmail handles POST /api/auth/verify-email: the one-time link e-mailed to the address is the credential.
func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !decodeBodyMax(w, r, &req, 1<<12) {
		return
	}
	if err := h.authService.VerifyEmail(r.Context(), req.Token); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "your e-mail address is confirmed"})
}

// writeJSON sends a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data) // the status line is sent; a write error means the client left
}

// writeError sends a standardized JSON error response.
func writeError(w http.ResponseWriter, status int, message string) {
	// Services signal ownership failures with "unauthorized to ..."; surface them as 403.
	if status == http.StatusBadRequest && strings.HasPrefix(message, "unauthorized to ") {
		status = http.StatusForbidden
	}
	// A governed record of another tenant, or an id that is not even an id, is "not found": nothing is confirmed about it.
	if message == service.ErrOtherTenant.Error() || (status == http.StatusBadRequest && invalidID.MatchString(message)) {
		status = http.StatusNotFound
	}
	id := w.Header().Get("X-Request-ID")
	if status == http.StatusInternalServerError {
		// What went wrong stays in the log, with the request's id; the person gets a plain sentence and the same id, never the
		// database or library error text.
		// #nosec G706 -- id is a validated token (middleware.RequestID); message is our own text, the log writer masks personal data
		log.Printf("internal error [%s]: %s", id, message)
		message = "something went wrong on our side; please try again"
	}
	writeJSON(w, status, models.ErrorResponse{Error: message, RequestID: id})
}
