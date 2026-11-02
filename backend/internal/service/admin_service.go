package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// AdminService manages admin operations such as user approvals and listings.
type AdminService struct {
	userRepo *repository.UserRepository
	audit    *AuditService
	sessions SessionRevoker // optional; set with SetSessionRevoker
}

// SetSessionRevoker makes a suspension or rejection end the person's sessions at once.
func (s *AdminService) SetSessionRevoker(r SessionRevoker) { s.sessions = r }

// NewAdminService creates a new AdminService.
func NewAdminService(userRepo *repository.UserRepository, audit *AuditService) *AdminService {
	return &AdminService{userRepo: userRepo, audit: audit}
}

// ListUsers retrieves accounts the requester may govern. A tenant's team only ever sees its own tenant's
// accounts (the tenant comes from the requester's stored profile, never from the request); the Platform
// Admin sees everyone and may narrow by place or tenant (tenantFilter: a tenant ID, or "none" for accounts
// that belong to no tenant yet).
func (s *AdminService) ListUsers(ctx context.Context, requesterID string, roleFilter, statusFilter, regionFilter, provinceFilter, municipalityFilter, barangayFilter, tenantFilter string) ([]models.User, error) {
	reqOID, err := bson.ObjectIDFromHex(requesterID)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}

	requester, err := s.userRepo.FindByID(ctx, reqOID)
	if err != nil {
		return nil, fmt.Errorf("requester not found: %w", err)
	}

	filter := bson.M{}

	switch requester.Role {
	case models.RoleSuperAdmin:
		// Platform Admin can filter by role, status, tenant, region, province, municipality, barangay
		if roleFilter != "" && roleFilter != "all" {
			filter["role"] = roleFilter
		}
		if statusFilter != "" && statusFilter != "all" {
			filter["status"] = statusFilter
		}
		if tenantFilter == "none" {
			filter["tenant_id"] = bson.M{"$exists": false}
		} else if tenantFilter != "" && tenantFilter != "all" {
			tid, err := bson.ObjectIDFromHex(tenantFilter)
			if err != nil {
				return nil, errors.New("invalid tenant ID")
			}
			filter["tenant_id"] = tid
		}
		for field, code := range map[string]string{"region_code": regionFilter, "province_code": provinceFilter, "municipality_code": municipalityFilter, "barangay_code": barangayFilter} {
			if c := placeCodeOf(code); c != "" {
				filter[field] = c
			}
		}
		// Don't list super_admin accounts in approval management
		if roleFilter == "" || roleFilter == "all" {
			filter["role"] = bson.M{"$ne": models.RoleSuperAdmin}
		}
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		if requester.Status != models.StatusApproved || requester.TenantID.IsZero() {
			return []models.User{}, nil // no tenant: fail closed
		}
		if !models.HasPermission(requester, models.PermUsersApprove) {
			return nil, errors.New("insufficient permissions")
		}
		// Never let query parameters change the tenant.
		filter["tenant_id"] = requester.TenantID

		// A Municipal/City Admin also manages the tenant's LGU staff; plain staff only see members.
		visible := []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}
		if requester.Role == models.RoleTenantAdmin {
			visible = append(visible, models.RoleLGUStaff)
		}
		if roleFilter != "" && roleFilter != "all" {
			allowed := false
			for _, r := range visible {
				if string(r) == roleFilter {
					allowed = true
				}
			}
			if !allowed {
				return nil, errors.New("insufficient permissions to view these accounts")
			}
			filter["role"] = roleFilter
		} else {
			filter["role"] = bson.M{"$in": visible}
		}
		// The tenant governs its whole municipality, but the list can be narrowed by barangay.
		if barangayFilter != "" && barangayFilter != "all" {
			filter["barangay"] = barangayFilter
		}
		if statusFilter != "" && statusFilter != "all" {
			filter["status"] = statusFilter
		}
	default:
		return nil, errors.New("insufficient permissions")
	}

	return s.userRepo.FindUsers(ctx, filter)
}

// ApproveUser approves a pending target user account if the requester is authorized.
// Only pending accounts may be approved.
func (s *AdminService) ApproveUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusApproved)
}

// RejectUser permanently rejects a pending or suspended target user account.
// Approved accounts cannot be directly rejected — they must be suspended first.
func (s *AdminService) RejectUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusRejected)
}

// SuspendUser suspends an approved account, blocking login.
// Super Admin can suspend any non-super-admin account.
// LGU Staff can only suspend farmer/buyer/supplier accounts in their jurisdiction.
func (s *AdminService) SuspendUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusSuspended)
}

// UnsuspendUser reinstates a suspended account back to approved status.
func (s *AdminService) UnsuspendUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusApproved)
}

// changeStatus is the unified authorization + state-machine enforcement for all status transitions.
func (s *AdminService) changeStatus(ctx context.Context, requesterID, targetUserID, newStatus string) error {
	reqOID, err := bson.ObjectIDFromHex(requesterID)
	if err != nil {
		return errors.New("invalid requester ID")
	}

	targetOID, err := bson.ObjectIDFromHex(targetUserID)
	if err != nil {
		return errors.New("invalid target user ID")
	}

	requester, err := s.userRepo.FindByID(ctx, reqOID)
	if err != nil {
		return fmt.Errorf("requester user not found: %w", err)
	}

	target, err := s.userRepo.FindByID(ctx, targetOID)
	if err != nil {
		return fmt.Errorf("target user not found: %w", err)
	}

	// The audit action is derived from the transition (unsuspend = approve of a suspended account).
	action := models.AuditUserApprove
	switch newStatus {
	case models.StatusRejected:
		action = models.AuditUserReject
	case models.StatusSuspended:
		action = models.AuditUserSuspend
	case models.StatusApproved:
		if target.Status == models.StatusSuspended {
			action = models.AuditUserUnsuspend
		}
	}
	entry := models.AuditEntry{
		Action:       action,
		TargetType:   "user",
		TargetID:     target.ID.Hex(),
		TargetLabel:  fmt.Sprintf("%s %s (%s)", target.FirstName, target.LastName, target.Role),
		TenantID:     target.TenantID,
		Region:       target.Region,
		Province:     target.Province,
		Municipality: target.Municipality,
		Changes:      map[string][2]string{"status": {target.Status, newStatus}},
	}
	deny := func(msg string) error {
		denied := entry
		denied.Outcome = models.AuditOutcomeDenied
		denied.Note = msg
		s.audit.Log(ctx, requester, denied)
		return errors.New(msg)
	}

	// ── Role-based target access checks ───────────────────────────────────────
	switch requester.Role {
	case models.RoleSuperAdmin:
		// Platform Admin cannot act on other Platform Admins
		if target.Role == models.RoleSuperAdmin {
			return deny("Super Admin accounts cannot be managed by other admins")
		}
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		if !canGovern(requester, target.TenantID) {
			_ = deny("unauthorized to manage users outside of your municipality") // audited as denied
			return ErrOtherTenant
		}
		if !models.HasPermission(requester, models.PermUsersApprove) {
			return deny("unauthorized to approve or suspend accounts")
		}
		if requester.Role == models.RoleLGUStaff && !isMemberRole(target.Role) {
			return deny("LGU Staff cannot modify staff or admin account status")
		}
		// A Municipal/City Admin manages members and LGU staff, never admins (including themselves).
		if requester.Role == models.RoleTenantAdmin && !isMemberRole(target.Role) && target.Role != models.RoleLGUStaff {
			return deny("administrator accounts are managed by the platform administrator")
		}
	default:
		return errors.New("insufficient permissions")
	}

	// ── State-machine transition validation ────────────────────────────────────
	currentStatus := target.Status

	switch newStatus {
	case models.StatusApproved:
		// Approve: only from pending
		// Unsuspend: only from suspended
		if currentStatus != models.StatusPending && currentStatus != models.StatusSuspended {
			return fmt.Errorf("cannot approve an account with status '%s'", currentStatus)
		}

	case models.StatusRejected:
		// Reject: only from pending or suspended — not directly from approved
		if currentStatus == models.StatusApproved {
			return errors.New("approved accounts cannot be rejected directly — suspend the account first")
		}
		if currentStatus == models.StatusRejected {
			return errors.New("account is already rejected")
		}

	case models.StatusSuspended:
		// Suspend: only approved accounts
		if currentStatus != models.StatusApproved {
			return fmt.Errorf("only approved accounts can be suspended (current status: '%s')", currentStatus)
		}

	default:
		return fmt.Errorf("unknown target status: %s", newStatus)
	}

	// A tenant must always keep one active Municipal/City Admin; suspend the tenant instead of its last admin.
	if target.Role == models.RoleTenantAdmin && (newStatus == models.StatusSuspended || newStatus == models.StatusRejected) {
		others, err := s.userRepo.Count(ctx, bson.M{
			"tenant_id": target.TenantID, "role": models.RoleTenantAdmin,
			"status": models.StatusApproved, "_id": bson.M{"$ne": target.ID},
		})
		if err != nil {
			return err
		}
		if others == 0 {
			return deny("a tenant must keep at least one active Municipal/City Admin; suspend the tenant instead")
		}
	}

	if err := s.userRepo.UpdateStatus(ctx, targetOID, newStatus); err != nil {
		return err
	}
	if newStatus == models.StatusSuspended || newStatus == models.StatusRejected {
		if s.sessions != nil {
			if err := s.sessions.RevokeUserSessions(ctx, targetOID, "account "+newStatus); err != nil {
				return err
			}
		}
	}
	s.audit.Log(ctx, requester, entry)
	return nil
}
