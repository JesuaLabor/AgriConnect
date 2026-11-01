package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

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

	writeJSON(w, http.StatusCreated, resp)
}

// Login handles POST /api/auth/login.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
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

	writeJSON(w, http.StatusOK, resp)
}

// AcceptInvite handles POST /api/auth/accept-invite: an invited person chooses their password.
func (h *AuthHandler) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req models.AcceptInviteRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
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
	writeJSON(w, http.StatusOK, resp)
}

// ForgotPassword handles POST /api/auth/forgot-password.
// Always returns 200 OK with a generic message to prevent email enumeration.
func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req models.ForgotPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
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

// writeJSON sends a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// writeError sends a standardized JSON error response.
func writeError(w http.ResponseWriter, status int, message string) {
	// Services signal ownership failures with "unauthorized to ..."; surface them as 403.
	if status == http.StatusBadRequest && strings.HasPrefix(message, "unauthorized to ") {
		status = http.StatusForbidden
	}
	writeJSON(w, status, models.ErrorResponse{Error: message})
}
