package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// AdminHandler handles user account administration endpoints.
type AdminHandler struct {
	adminService *service.AdminService
}

// NewAdminHandler creates a new AdminHandler.
func NewAdminHandler(adminService *service.AdminService) *AdminHandler {
	return &AdminHandler{adminService: adminService}
}

// ListUsers handles GET /api/admin/users.
func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	roleFilter := r.URL.Query().Get("role")
	statusFilter := r.URL.Query().Get("status")
	// Places are filtered by PSGC code (never by spelling).
	regionFilter := r.URL.Query().Get("regionCode")
	provinceFilter := r.URL.Query().Get("provinceCode")
	municipalityFilter := r.URL.Query().Get("municipalityCode")
	barangayFilter := r.URL.Query().Get("barangayCode")
	tenantFilter := r.URL.Query().Get("tenantId")

	q := r.URL.Query()
	users, err := h.adminService.ListUsersPage(r.Context(), userID, roleFilter, statusFilter, regionFilter, provinceFilter, municipalityFilter, barangayFilter, tenantFilter, q.Get("q"), repository.PageFrom(q.Get("limit"), q.Get("before")))
	if errors.Is(err, repository.ErrBadCursor) {
		writeError(w, http.StatusBadRequest, "invalid cursor")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, users)
}

// ApproveUser handles PUT /api/admin/users/{id}/approve.
func (h *AdminHandler) ApproveUser(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetID := chi.URLParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	if err := h.adminService.ApproveUser(r.Context(), userID, targetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "user approved successfully"})
}

// RejectUser handles PUT /api/admin/users/{id}/reject.
func (h *AdminHandler) RejectUser(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetID := chi.URLParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	var body struct {
		Reason string `json:"reason"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if err := h.adminService.RejectUser(r.Context(), userID, targetID, body.Reason); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "user rejected successfully"})
}

// DeactivateUser handles PUT /api/admin/users/{id}/deactivate.
func (h *AdminHandler) DeactivateUser(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := h.adminService.DeactivateUser(r.Context(), userID, chi.URLParam(r, "id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "user deactivated successfully"})
}

// SuspendUser handles PUT /api/admin/users/{id}/suspend.
func (h *AdminHandler) SuspendUser(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetID := chi.URLParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	if err := h.adminService.SuspendUser(r.Context(), userID, targetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "user suspended successfully"})
}

// UnsuspendUser handles PUT /api/admin/users/{id}/unsuspend.
func (h *AdminHandler) UnsuspendUser(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetID := chi.URLParam(r, "id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	if err := h.adminService.UnsuspendUser(r.Context(), userID, targetID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "user unsuspended successfully"})
}
