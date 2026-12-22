package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// AdminService manages admin operations such as user approvals and listings.
type AdminService struct {
	userRepo *repository.UserRepository
	audit    *AuditService
	sessions SessionRevoker                     // optional; set with SetSessionRevoker
	tenants  *repository.TenantRepository       // optional; set with SetTenantRepo (seat accounting for staff)
	notifs   *repository.NotificationRepository // optional; set with SetNotifier
	email    *EmailService
}

// SetNotifier makes a decision on an account reach the person (in the app, and by e-mail: someone waiting for approval cannot sign in to see it).
func (s *AdminService) SetNotifier(n *repository.NotificationRepository, e *EmailService) {
	s.notifs, s.email = n, e
}

// SetTenantRepo lets a staff account's status change take or give back its seat.
func (s *AdminService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }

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
	return s.ListUsersPage(ctx, requesterID, roleFilter, statusFilter, regionFilter, provinceFilter, municipalityFilter, barangayFilter, tenantFilter, "", repository.Page{})
}

// ListUsersPage is ListUsers one page at a time (newest first; no limit = the newest repository.MaxUnpaged accounts).
func (s *AdminService) ListUsersPage(ctx context.Context, requesterID string, roleFilter, statusFilter, regionFilter, provinceFilter, municipalityFilter, barangayFilter, tenantFilter, search string, page repository.Page) ([]models.User, error) {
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

	addUserSearch(filter, search)
	return s.userRepo.FindUsersPage(ctx, filter, page)
}

// addUserSearch narrows filter to accounts where every word (at most 5) is contained, case-insensitively and
// literally, in the name, e-mail, place or phone. It only adds an $and clause, so tenant scope is never widened.
func addUserSearch(filter bson.M, search string) {
	var words []string
	for _, w := range strings.Fields(search) {
		if len([]rune(w)) >= 2 { // a single letter would match nearly everyone
			words = append(words, repository.QuoteSearch(w))
		}
	}
	if len(words) > 5 {
		words = words[:5]
	}
	re := func(p string) bson.Regex { return bson.Regex{Pattern: p, Options: "i"} }
	and, _ := filter["$and"].(bson.A)
	for _, w := range words {
		or := bson.A{}
		for _, f := range []string{"first_name", "last_name", "email", "municipality", "barangay", "phone"} {
			or = append(or, bson.M{f: re(w)})
		}
		// Phones are stored as +63...: a local 09xx number also matches its +639xx form.
		if strings.HasPrefix(w, "0") && strings.Trim(w, "0123456789") == "" {
			or = append(or, bson.M{"phone": re("63" + w[1:])})
		}
		and = append(and, bson.M{"$or": or})
	}
	if len(and) > 0 {
		filter["$and"] = and
	}
}

// ApproveUser approves a pending account (or reactivates a deactivated one) if the requester is authorized.
func (s *AdminService) ApproveUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusApproved, "")
}

// RejectUser rejects a pending or suspended account. The reason is required: the person sees it when they try to sign in.
// Approved accounts cannot be directly rejected; they must be suspended first.
func (s *AdminService) RejectUser(ctx context.Context, requesterID string, targetUserID string, reason string) error {
	reason = clean(reason, maxReasonLen)
	if len([]rune(reason)) < 3 {
		return errors.New("a reason is required to reject an account (it is shown to the person)")
	}
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusRejected, reason)
}

// SuspendUser suspends an approved account, blocking login.
// Super Admin can suspend any non-super-admin account.
// LGU Staff can only suspend farmer/buyer/supplier accounts in their jurisdiction.
func (s *AdminService) SuspendUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusSuspended, "")
}

// UnsuspendUser reinstates a suspended account back to approved status.
func (s *AdminService) UnsuspendUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusApproved, "")
}

// DeactivateUser retires an account that left (a staff member who moved on): it cannot sign in and holds no seat.
func (s *AdminService) DeactivateUser(ctx context.Context, requesterID string, targetUserID string) error {
	return s.changeStatus(ctx, requesterID, targetUserID, models.StatusDeactivated, "")
}

// changeStatus is the unified authorization + state-machine enforcement for all status transitions.
func (s *AdminService) changeStatus(ctx context.Context, requesterID, targetUserID, newStatus, reason string) error {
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

	if target.AnonymizedAt != nil {
		return errors.New("this account was deleted and cannot be restored")
	}

	// The audit action is derived from the transition (unsuspend = approve of a suspended account).
	action := models.AuditUserApprove
	switch newStatus {
	case models.StatusRejected:
		action = models.AuditUserReject
	case models.StatusSuspended:
		action = models.AuditUserSuspend
	case models.StatusDeactivated:
		action = models.AuditUserDeactivate
	case models.StatusApproved:
		switch target.Status {
		case models.StatusSuspended:
			action = models.AuditUserUnsuspend
		case models.StatusDeactivated:
			action = models.AuditUserReactivate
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

	// ── State-machine transition validation (the table is in accountstate.go) ──
	if !transitionAllowed(target.Status, newStatus) {
		return transitionError(target.Status, newStatus)
	}

	// A tenant must always keep one active Municipal/City Admin; suspend the tenant instead of its last admin.
	// shortcut: counted before the change, so two admins deactivating each other at the same moment could both pass; guard with a transaction when it matters.
	if target.Role == models.RoleTenantAdmin && (newStatus == models.StatusSuspended || newStatus == models.StatusRejected || newStatus == models.StatusDeactivated) {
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

	// A staff account that becomes active takes a seat (checked atomically before the change); one that stops being active gives it back.
	takesSeat := s.tenants != nil && !target.TenantID.IsZero() && !holdsSeat(target) && models.IsStaffRole(target.Role) && newStatus == models.StatusApproved
	givesSeat := s.tenants != nil && !target.TenantID.IsZero() && holdsSeat(target) && newStatus != models.StatusApproved
	if takesSeat {
		ok, err := s.tenants.ReserveSeat(ctx, target.TenantID)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("seat limit reached; ask the platform administrator to raise it before reactivating this account")
		}
	}

	// One conditional update on the status that was loaded: only the request that wins audits, notifies and ends sessions.
	won, err := s.userRepo.TransitionStatus(ctx, targetOID, target.Status, newStatus, reason, time.Now())
	if err != nil || !won {
		if takesSeat {
			_ = s.tenants.ReleaseSeat(context.WithoutCancel(ctx), target.TenantID)
		}
		if err != nil {
			return err
		}
		return ErrStatusChanged
	}
	if givesSeat {
		_ = s.tenants.ReleaseSeat(context.WithoutCancel(ctx), target.TenantID)
	}
	if newStatus != models.StatusApproved && s.sessions != nil {
		if err := s.sessions.RevokeUserSessions(ctx, targetOID, "account "+newStatus); err != nil {
			return err
		}
	}
	entry.Note = reason
	s.notifyDecision(ctx, target, newStatus, reason)
	s.audit.Log(ctx, requester, entry)
	return nil
}

// notifyDecision tells the person what was decided about their account. A failure to tell never undoes the decision.
// NotifyDecision is notifyDecision for other services (an invitation that approves a waiting registration).
func (s *AdminService) NotifyDecision(ctx context.Context, target *models.User, to, reason string) {
	s.notifyDecision(ctx, target, to, reason)
}

func (s *AdminService) notifyDecision(ctx context.Context, target *models.User, to, reason string) {
	var title, msg string
	switch {
	case to == models.StatusApproved && target.Status == models.StatusPending:
		title, msg = "Your account was approved", "Your municipality approved your AgriConnect account. You can sign in now."
	case to == models.StatusApproved:
		title, msg = "Your account is active again", "Your AgriConnect account was restored. You can sign in."
	case to == models.StatusRejected:
		title, msg = "Your registration was not approved", "Your municipality did not approve your registration. Reason: "+reason
	case to == models.StatusSuspended:
		title, msg = "Your account was suspended", "Your AgriConnect account was suspended. Please contact your municipality."
	default:
		return
	}
	if s.notifs != nil {
		_ = s.notifs.CreateNotification(context.WithoutCancel(ctx), &models.Notification{UserID: target.ID, Title: title, Message: msg, Type: models.NotifTypeSystem})
	}
	if err := s.email.SendAccountNotice(target.Email, target.FirstName, title, msg); err != nil {
		log.Printf("⚠️  could not e-mail the decision to a person: %v", err)
	}
}
