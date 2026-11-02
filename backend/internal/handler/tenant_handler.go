package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// TenantHandler serves the Platform Admin's tenant management and each tenant's team management.
type TenantHandler struct {
	svc *service.TenantService
}

// NewTenantHandler creates a TenantHandler.
func NewTenantHandler(svc *service.TenantService) *TenantHandler { return &TenantHandler{svc: svc} }

func writeTenantError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	case errors.Is(err, repository.ErrTenantNotFound), errors.Is(err, repository.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrTenantConflict), strings.Contains(err.Error(), "already registered"):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// decode reads a small JSON body (1 MB max).
func decode(w http.ResponseWriter, r *http.Request, v interface{}) bool { return decodeBody(w, r, v) }

func actor(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := middleware.GetUserID(r.Context())
	if id == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	return id, true
}

// ---- Platform Admin: /api/platform/tenants ----

// CreateTenant handles POST /api/platform/tenants.
func (h *TenantHandler) CreateTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.CreateTenantRequest
	if !decode(w, r, &req) {
		return
	}
	res, err := h.svc.CreateTenant(r.Context(), id, req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// ListTenants handles GET /api/platform/tenants.
func (h *TenantHandler) ListTenants(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ListTenants(r.Context(), id)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GetTenant handles GET /api/platform/tenants/{id}.
func (h *TenantHandler) GetTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.GetTenant(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// UpdateTenant handles PUT /api/platform/tenants/{id}.
func (h *TenantHandler) UpdateTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.UpdateTenantRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.UpdateTenant(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SetTenantStatus handles PUT /api/platform/tenants/{id}/status.
func (h *TenantHandler) SetTenantStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.TenantStatusRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.SetTenantStatus(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateTenantAdmin handles POST /api/platform/tenants/{id}/admin.
func (h *TenantHandler) CreateTenantAdmin(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.TenantAdminInput
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.CreateTenantAdmin(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// ListTenantStaff handles GET /api/platform/tenants/{id}/staff.
func (h *TenantHandler) ListTenantStaff(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ListStaff(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- A tenant's own team: /api/tenant ----

// Me handles GET /api/tenant/me.
func (h *TenantHandler) Me(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Me(r.Context(), id)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ListStaff handles GET /api/tenant/staff.
func (h *TenantHandler) ListStaff(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ListStaff(r.Context(), id, "")
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateStaff handles POST /api/tenant/staff.
func (h *TenantHandler) CreateStaff(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.CreateStaffRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.CreateStaff(r.Context(), id, req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// UpdateStaff handles PUT /api/tenant/staff/{id}.
func (h *TenantHandler) UpdateStaff(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.UpdateStaffRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.UpdateStaff(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ResendInvite handles POST /api/tenant/invites/{id}/resend (and the Platform Admin's copy under /api/platform).
func (h *TenantHandler) ResendInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ResendInvite(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// RevokeInvite handles DELETE /api/tenant/invites/{id} (and the Platform Admin's copy under /api/platform).
func (h *TenantHandler) RevokeInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.svc.RevokeInvite(r.Context(), id, chi.URLParam(r, "id")); err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "invitation revoked"})
}

// InviteMember handles POST /api/tenant/invites.
func (h *TenantHandler) InviteMember(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.InviteMemberRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.InviteMember(r.Context(), id, req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// BulkInvite handles POST /api/tenant/invites/bulk.
func (h *TenantHandler) BulkInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.BulkInviteRequest
	if !decode(w, r, &req) {
		return
	}
	out, err := h.svc.BulkInvite(r.Context(), id, req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// StartBulkInvite handles POST /api/tenant/invites/bulk-jobs: the batch runs in the background.
func (h *TenantHandler) StartBulkInvite(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.BulkInviteRequest
	if !decode(w, r, &req) {
		return
	}
	job, err := h.svc.StartBulkInvite(r.Context(), id, req)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

// GetInviteJob handles GET /api/tenant/invites/bulk-jobs/{id}.
func (h *TenantHandler) GetInviteJob(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	job, err := h.svc.InviteJob(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, repository.ErrInviteJobNotFound) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// ListInvites handles GET /api/tenant/invites.
func (h *TenantHandler) ListInvites(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ListInvites(r.Context(), id)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
