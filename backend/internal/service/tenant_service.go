package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	defaultSeatLimit = 5
	defaultTrialDays = 30
	maxTrialDays     = 365
	maxBulkInvites   = 200
	maxPositionLen   = 80
)

// ErrTenantConflict is returned when a tenant for the same place already exists.
var ErrTenantConflict = repository.ErrDuplicateTenant

// TenantService manages tenants (Platform Admin) and each tenant's own team: Municipal/City Admin,
// LGU staff and the invitation of farmers, buyers and suppliers.
type TenantService struct {
	tenants  *repository.TenantRepository
	users    *repository.UserRepository
	invites  *InviteService
	audit    *AuditService
	sessions SessionRevoker                                                    // optional; set with SetSessionRevoker
	jobs     *repository.InviteJobRepository                                   // optional; set with SetInviteJobs
	decided  func(ctx context.Context, target *models.User, to, reason string) // optional: tells a person their registration was approved
}

// SetDecisionNotifier lets an invite that approves a waiting registration notify the person like any approval.
func (s *TenantService) SetDecisionNotifier(f func(ctx context.Context, target *models.User, to, reason string)) {
	s.decided = f
}

// SetSessionRevoker makes a change of a staff member's permissions end their sessions at once.
func (s *TenantService) SetSessionRevoker(r SessionRevoker) { s.sessions = r }

// NewTenantService creates a TenantService.
func NewTenantService(tenants *repository.TenantRepository, users *repository.UserRepository, invites *InviteService, audit *AuditService) *TenantService {
	return &TenantService{tenants: tenants, users: users, invites: invites, audit: audit}
}

// CreateTenantResult is a new tenant and, when requested, its first admin's invite.
type CreateTenantResult struct {
	Tenant models.TenantSummary `json:"tenant"`
	Admin  *models.InviteResult `json:"admin,omitempty"`
}

func (s *TenantService) loadActor(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("requester not found: %w", err)
	}
	if u.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	return u, nil
}

func (s *TenantService) platformAdmin(ctx context.Context, id string) (*models.User, error) {
	u, err := s.loadActor(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	return u, nil
}

func parseEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", errors.New("email is required")
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return "", errors.New("invalid email address")
	}
	return email, nil
}

func clean(s string, max int) string { return clip(strings.Join(strings.Fields(s), " "), max) }

// staffSeats counts the tenant's team members that occupy a seat (active admins and staff).
func (s *TenantService) staffSeats(ctx context.Context, tenantID bson.ObjectID) (int64, error) {
	return s.users.Count(ctx, holdsSeatFilter(tenantID))
}

// holdsSeat is the one definition of "occupies a staff seat": a Municipal/City Admin or LGU staff account that is approved (an
// invited account that has not accepted yet is approved, so it holds its seat; a revoked invite is deleted, a suspended, rejected or
// deactivated account does not). holdsSeatFilter is the same rule as a query, for the recount.
func holdsSeat(u *models.User) bool {
	return models.IsStaffRole(u.Role) && u.Status == models.StatusApproved
}

func holdsSeatFilter(tenantID bson.ObjectID) bson.M {
	return bson.M{"tenant_id": tenantID, "role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}, "status": models.StatusApproved}
}

// reserveSeat takes a seat for a staff account about to be created or reactivated, or says the limit is reached. The check and the
// reservation are one atomic update, so twenty invitations at once cannot go past the limit.
func (s *TenantService) reserveSeat(ctx context.Context, t *models.Tenant) error {
	ok, err := s.tenants.ReserveSeat(ctx, t.ID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("seat limit reached (%d of %d); ask the platform administrator to raise it", t.SeatLimit, t.SeatLimit)
	}
	return nil
}

func (s *TenantService) releaseSeat(ctx context.Context, tenantID bson.ObjectID) {
	if err := s.tenants.ReleaseSeat(context.WithoutCancel(ctx), tenantID); err != nil {
		log.Printf("⚠️  %v", err)
	}
}

// ReconcileSeats recounts the seats of every tenant and corrects the counters; it reports how many were wrong. Run at start and daily.
func (s *TenantService) ReconcileSeats(ctx context.Context) (checked, fixed int, err error) {
	all, err := s.tenants.List(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, t := range all {
		n, err := s.staffSeats(ctx, t.ID)
		if err != nil {
			return checked, fixed, err
		}
		checked++
		if int64(t.SeatsUsed) != n {
			if err := s.tenants.SetSeatsUsed(ctx, t.ID, n); err != nil {
				return checked, fixed, err
			}
			fixed++
		}
	}
	return checked, fixed, nil
}

func (s *TenantService) summary(ctx context.Context, t *models.Tenant) (models.TenantSummary, error) {
	sum := models.TenantSummary{Tenant: *t, EffectiveStatus: t.EffectiveStatus(time.Now()), Subscription: t.Subscription, AIDisabled: t.AIDisabled}
	var err error
	if sum.StaffCount, err = s.staffSeats(ctx, t.ID); err != nil {
		return sum, err
	}
	if sum.MemberCount, err = s.users.Count(ctx, bson.M{"tenant_id": t.ID, "role": bson.M{"$in": []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}}}); err != nil {
		return sum, err
	}
	if sum.PendingCount, err = s.users.Count(ctx, bson.M{"tenant_id": t.ID, "status": models.StatusPending}); err != nil {
		return sum, err
	}
	admins, err := s.users.FindUsers(ctx, bson.M{"tenant_id": t.ID, "role": models.RoleTenantAdmin, "status": models.StatusApproved})
	if err == nil && len(admins) > 0 {
		sum.AdminEmail = admins[len(admins)-1].Email // oldest first admin
	}
	return sum, nil
}

// attachMembers links farmers, buyers and suppliers that registered for this place before the tenant existed.
func (s *TenantService) attachMembers(ctx context.Context, t *models.Tenant) (int64, error) {
	filter := bson.M{
		"tenant_id":         bson.M{"$exists": false},
		"role":              bson.M{"$in": []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}},
		"municipality_code": t.MunicipalityCode,
	}
	return s.users.UpdateMany(ctx, filter, bson.M{"tenant_id": t.ID})
}

func (s *TenantService) tenantAudit(t *models.Tenant, action string) models.AuditEntry {
	return models.AuditEntry{
		Action:       action,
		TenantID:     t.ID,
		TargetType:   "tenant",
		TargetID:     t.ID.Hex(),
		TargetLabel:  t.Name,
		Region:       t.Region,
		Province:     t.Province,
		Municipality: t.Municipality,
	}
}

// CreateTenant registers a subscribing municipality or city and, optionally, invites its first admin.
func (s *TenantService) CreateTenant(ctx context.Context, actorID string, req models.CreateTenantRequest) (*CreateTenantResult, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}

	name := clean(req.Name, 120)
	// The place is always chosen from the PSGC list: official names and codes, one tenant per city or municipality code.
	loc, err := locate(req.LocationCode)
	if err != nil {
		return nil, err
	}
	if loc.MunicipalityCode == "" {
		return nil, errors.New("choose the city or municipality, not only the region or province")
	}
	region, province, muni := loc.Region, loc.Province, loc.Municipality
	codes := models.PlaceCodes{RegionCode: loc.RegionCode, ProvinceCode: loc.ProvinceCode, MunicipalityCode: loc.MunicipalityCode}
	if name == "" {
		return nil, errors.New("tenant name is required")
	}
	typ := req.Type
	if typ == "" {
		typ = models.TenantMunicipality
	}
	if typ != models.TenantMunicipality && typ != models.TenantCity {
		return nil, errors.New("type must be municipality or city")
	}
	status := req.Status
	if status == "" {
		status = models.TenantTrial
	}
	if status != models.TenantTrial && status != models.TenantActive {
		return nil, errors.New("a new tenant starts as trial or active")
	}
	seats := req.SeatLimit
	if seats < 0 {
		return nil, errors.New("seat limit cannot be negative")
	}
	if seats == 0 {
		seats = defaultSeatLimit // on update, 0 means unlimited
	}

	now := time.Now()
	t := &models.Tenant{
		Name: name, Type: typ, Region: region, Province: province, Municipality: muni, PlaceCodes: codes,
		Status: status, Plan: clean(req.Plan, 60), SeatLimit: seats,
		Contact:   models.TenantContact{Name: clean(req.Contact.Name, 100), Email: strings.TrimSpace(req.Contact.Email), Phone: clean(req.Contact.Phone, 40)},
		CreatedBy: actor.ID,
	}
	if status == models.TenantTrial {
		days := req.TrialDays
		if days <= 0 {
			days = defaultTrialDays
		}
		if days > maxTrialDays {
			days = maxTrialDays
		}
		end := now.AddDate(0, 0, days)
		t.TrialEndsAt = &end
	} else {
		t.ActivatedAt = &now
	}
	if err := s.tenants.Create(ctx, t); err != nil {
		return nil, err
	}
	attached, err := s.attachMembers(ctx, t)
	if err != nil {
		return nil, err
	}

	entry := s.tenantAudit(t, models.AuditTenantCreate)
	entry.Changes = map[string][2]string{"status": {"", status}}
	entry.Note = fmt.Sprintf("attached %d existing accounts", attached)
	s.audit.Log(ctx, actor, entry)

	res := &CreateTenantResult{}
	if req.Admin != nil {
		inv, err := s.CreateTenantAdmin(ctx, actorID, t.ID.Hex(), *req.Admin)
		if err != nil {
			// The tenant exists; report the admin failure without hiding that.
			res.Admin = &models.InviteResult{Email: req.Admin.Email, Status: "failed", Error: err.Error()}
		} else {
			res.Admin = inv
		}
	}
	if res.Tenant, err = s.summary(ctx, t); err != nil {
		return nil, err
	}
	return res, nil
}

// ListTenants returns every tenant with its counts (Platform Admin only).
func (s *TenantService) ListTenants(ctx context.Context, actorID string) ([]models.TenantSummary, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	all, err := s.tenants.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.TenantSummary, 0, len(all))
	for i := range all {
		sum, err := s.summary(ctx, &all[i]) // shortcut: 4 counts per tenant; use one aggregation past a few hundred tenants
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	return out, nil
}

// GetTenant returns one tenant with its counts (Platform Admin only).
func (s *TenantService) GetTenant(ctx context.Context, actorID, id string) (*models.TenantSummary, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	t, err := s.tenantByID(ctx, id)
	if err != nil {
		return nil, err
	}
	sum, err := s.summary(ctx, t)
	return &sum, err
}

func (s *TenantService) tenantByID(ctx context.Context, id string) (*models.Tenant, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid tenant ID")
	}
	return s.tenants.FindByID(ctx, oid)
}

// UpdateTenant changes a tenant's name, plan, seat limit, contact or trial length (Platform Admin only).
func (s *TenantService) UpdateTenant(ctx context.Context, actorID, id string, req models.UpdateTenantRequest) (*models.TenantSummary, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.tenantByID(ctx, id)
	if err != nil {
		return nil, err
	}
	set := bson.M{}
	changes := map[string][2]string{}
	if req.Name != nil {
		n := clean(*req.Name, 120)
		if n == "" {
			return nil, errors.New("tenant name is required")
		}
		set["name"], changes["name"] = n, [2]string{t.Name, n}
	}
	if req.Plan != nil {
		if t.PlanCode != "" {
			return nil, errors.New("this tenant's plan is changed in its subscription")
		}
		p := clean(*req.Plan, 60)
		set["plan"], changes["plan"] = p, [2]string{t.Plan, p}
	}
	if req.SeatLimit != nil {
		if *req.SeatLimit < 0 {
			return nil, errors.New("seat limit cannot be negative")
		}
		used, err := s.staffSeats(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if *req.SeatLimit > 0 && int64(*req.SeatLimit) < used {
			return nil, fmt.Errorf("seat limit cannot be below the %d seats already in use", used)
		}
		set["seat_limit"], changes["seatLimit"] = *req.SeatLimit, [2]string{fmt.Sprint(t.SeatLimit), fmt.Sprint(*req.SeatLimit)}
		set["seats_used"] = used // a change of the limit starts from a fresh recount
	}
	if req.Contact != nil {
		c := models.TenantContact{Name: clean(req.Contact.Name, 100), Email: strings.TrimSpace(req.Contact.Email), Phone: clean(req.Contact.Phone, 40)}
		set["contact"] = c
	}
	if req.ExtendTrialDays != nil {
		d := *req.ExtendTrialDays
		if d <= 0 || d > maxTrialDays {
			return nil, fmt.Errorf("extend trial by 1 to %d days", maxTrialDays)
		}
		from := time.Now()
		if t.TrialEndsAt != nil && t.TrialEndsAt.After(from) {
			from = *t.TrialEndsAt
		}
		end := from.AddDate(0, 0, d)
		set["trial_ends_at"] = end
		before := ""
		if t.TrialEndsAt != nil {
			before = t.TrialEndsAt.Format("2006-01-02")
		}
		changes["trialEndsAt"] = [2]string{before, end.Format("2006-01-02")}
	}
	if len(set) == 0 {
		return nil, errors.New("nothing to update")
	}
	if err := s.tenants.Update(ctx, t.ID, set); err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditTenantUpdate)
	entry.Changes = changes
	s.audit.Log(ctx, actor, entry)
	return s.GetTenant(ctx, actorID, id)
}

// SetTenantStatus moves a tenant between trial, active, suspended and cancelled (Platform Admin only).
// A suspended or cancelled tenant's staff lose access within the account-status cache window (15 s).
func (s *TenantService) SetTenantStatus(ctx context.Context, actorID, id string, req models.TenantStatusRequest) (*models.TenantSummary, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if !models.ValidTenantStatus[req.Status] {
		return nil, errors.New("status must be trial, active, suspended or cancelled")
	}
	t, err := s.tenantByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.Status == req.Status {
		return nil, fmt.Errorf("tenant is already %s", req.Status)
	}
	now := time.Now()
	set := bson.M{"status": req.Status}
	switch req.Status {
	case models.TenantActive:
		set["activated_at"] = now
	case models.TenantSuspended, models.TenantCancelled:
		set["suspended_at"] = now
	case models.TenantTrial:
		set["trial_ends_at"] = now.AddDate(0, 0, defaultTrialDays) // a restarted trial runs the default length
	}
	if err := s.tenants.Update(ctx, t.ID, set); err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditTenantStatus)
	entry.Changes = map[string][2]string{"status": {t.Status, req.Status}}
	entry.Note = req.Note
	s.audit.Log(ctx, actor, entry)
	return s.GetTenant(ctx, actorID, id)
}

// newInvitedUser builds an account that can only be used after its owner sets a password.
func newInvitedUser(t *models.Tenant, role models.Role, email, first, last, barangay, position string, createdBy bson.ObjectID) *models.User {
	return &models.User{
		Email: email, Password: unusablePassword, Role: role,
		FirstName: first, LastName: last, Position: position,
		// The tenant's canonical place, so isolation never depends on how a person typed their town.
		Region: t.Region, Province: t.Province, Municipality: t.Municipality, Barangay: barangay,
		PlaceCodes: models.PlaceCodes{RegionCode: t.RegionCode, ProvinceCode: t.ProvinceCode, MunicipalityCode: t.MunicipalityCode},
		TenantID:   t.ID, Status: models.StatusApproved, IsVerified: true, MustSetPassword: true, CreatedBy: createdBy,
		Invite: &models.InviteInfo{InvitedBy: createdBy, InvitedAt: time.Now()},
	}
}

// createInvited inserts u and issues its invite. A failed email is not a failed invite: the account exists
// and the link is returned so the inviter can pass it on.
func (s *TenantService) createInvited(ctx context.Context, t *models.Tenant, u *models.User) (*models.InviteResult, error) {
	if _, err := s.users.FindByEmail(ctx, u.Email); err == nil {
		return nil, errors.New("email already registered")
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, err
	}
	created, err := s.users.FindByEmail(ctx, u.Email)
	if err != nil {
		return nil, err
	}
	res := &models.InviteResult{Email: created.Email, Status: "invited", UserID: created.ID.Hex()}
	link, emailed, err := s.invites.Issue(ctx, created, t.Name)
	if err != nil && link == "" {
		return nil, fmt.Errorf("account created but the invite could not be issued: %w", err)
	}
	if !emailed {
		res.InviteLink = link
		s.revealLink(ctx, created.ID, created.CreatedBy)
		if err != nil {
			res.Error = "email could not be sent; share the link with the person directly"
		}
	}
	return res, nil
}

// CreateTenantAdmin invites a tenant's Municipal/City Admin (Platform Admin only).
func (s *TenantService) CreateTenantAdmin(ctx context.Context, actorID, tenantID string, in models.TenantAdminInput) (*models.InviteResult, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.tenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if t.Status == models.TenantCancelled {
		return nil, errors.New("tenant is cancelled")
	}
	email, err := parseEmail(in.Email)
	if err != nil {
		return nil, err
	}
	first, last := clean(in.FirstName, 60), clean(in.LastName, 60)
	if first == "" || last == "" {
		return nil, errors.New("first name and last name are required")
	}
	if err := s.reserveSeat(ctx, t); err != nil {
		return nil, err
	}
	res, err := s.createInvited(ctx, t, newInvitedUser(t, models.RoleTenantAdmin, email, first, last, "", clean(in.Position, maxPositionLen), actor.ID))
	if err != nil {
		s.releaseSeat(ctx, t.ID)
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditUserCreate)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "user", res.UserID, fmt.Sprintf("%s %s (tenant_admin)", first, last)
	s.audit.Log(ctx, actor, entry)
	return res, nil
}

// teamActor loads the requester and the tenant they manage. Only a Municipal/City Admin passes unless
// perm is a staff permission the requester holds.
func (s *TenantService) teamActor(ctx context.Context, actorID, perm string) (*models.User, *models.Tenant, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	if !models.IsStaffRole(actor.Role) || actor.TenantID.IsZero() {
		return nil, nil, ErrForbidden
	}
	if err := authorize(actor, actor.TenantID, perm); err != nil {
		return nil, nil, err
	}
	t, err := s.tenants.FindByID(ctx, actor.TenantID)
	if err != nil {
		return nil, nil, err
	}
	return actor, t, nil
}

// Me describes the caller's own tenant.
func (s *TenantService) Me(ctx context.Context, actorID string) (*models.TenantMe, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if !models.IsStaffRole(actor.Role) || actor.TenantID.IsZero() {
		return nil, ErrForbidden
	}
	t, err := s.tenants.FindByID(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	used, err := s.staffSeats(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	perms := actor.Permissions
	if actor.Role == models.RoleTenantAdmin {
		perms = append(append([]string{}, models.StaffPermissions...), models.PermStaffManage, models.PermBillingView, models.PermDataExport, models.PermAIUse)
	}
	if perms == nil {
		perms = []string{}
	}
	return &models.TenantMe{Tenant: *t, EffectiveStatus: t.EffectiveStatus(time.Now()), SeatsUsed: used, Permissions: perms}, nil
}

// ListStaff lists a tenant's admins and staff. A Municipal/City Admin sees their own tenant; the Platform
// Admin passes the tenant ID.
func (s *TenantService) ListStaff(ctx context.Context, actorID, tenantID string) ([]models.User, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	var tid bson.ObjectID
	switch actor.Role {
	case models.RoleSuperAdmin:
		t, err := s.tenantByID(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		tid = t.ID
	case models.RoleTenantAdmin:
		tid = actor.TenantID
	default:
		return nil, ErrForbidden
	}
	if tid.IsZero() {
		return []models.User{}, nil
	}
	return s.users.FindUsers(ctx, bson.M{"tenant_id": tid, "role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}})
}

func resolvePermissions(preset string, perms []string) ([]string, error) {
	if preset != "" {
		p, ok := models.PermissionPresets[preset]
		if !ok {
			return nil, errors.New("unknown permission preset")
		}
		perms = p
	}
	norm, ok := models.NormalizePermissions(perms)
	if !ok {
		return nil, errors.New("unknown permission")
	}
	if len(norm) == 0 {
		return nil, errors.New("choose a preset or at least one permission")
	}
	return norm, nil
}

// CreateStaff invites an LGU staff member into the caller's tenant (Municipal/City Admin only).
func (s *TenantService) CreateStaff(ctx context.Context, actorID string, req models.CreateStaffRequest) (*models.InviteResult, error) {
	actor, t, err := s.teamActor(ctx, actorID, models.PermStaffManage)
	if err != nil {
		return nil, err
	}
	email, err := parseEmail(req.Email)
	if err != nil {
		return nil, err
	}
	first, last := clean(req.FirstName, 60), clean(req.LastName, 60)
	if first == "" || last == "" {
		return nil, errors.New("first name and last name are required")
	}
	perms, err := resolvePermissions(req.Preset, req.Permissions)
	if err != nil {
		return nil, err
	}
	if err := s.reserveSeat(ctx, t); err != nil {
		return nil, err
	}
	u := newInvitedUser(t, models.RoleLGUStaff, email, first, last, "", clean(req.Position, maxPositionLen), actor.ID)
	u.Permissions = perms
	res, err := s.createInvited(ctx, t, u)
	if err != nil {
		s.releaseSeat(ctx, t.ID)
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditUserCreate)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "user", res.UserID, fmt.Sprintf("%s %s (lgu_staff)", first, last)
	entry.Changes = map[string][2]string{"permissions": {"", strings.Join(perms, ",")}}
	s.audit.Log(ctx, actor, entry)
	return res, nil
}

// UpdateStaff changes an LGU staff member's name or permissions (Municipal/City Admin only).
func (s *TenantService) UpdateStaff(ctx context.Context, actorID, targetID string, req models.UpdateStaffRequest) (*models.User, error) {
	actor, t, err := s.teamActor(ctx, actorID, models.PermStaffManage)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(targetID)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	target, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	// Only plain staff of the caller's own tenant; admins are managed by the Platform Admin.
	if target.TenantID != t.ID {
		return nil, ErrOtherTenant
	}
	if target.Role != models.RoleLGUStaff {
		return nil, ErrForbidden
	}
	set := bson.M{}
	changes := map[string][2]string{}
	if req.FirstName != nil {
		n := clean(*req.FirstName, 60)
		if n == "" {
			return nil, errors.New("first name is required")
		}
		set["first_name"] = n
		if n != target.FirstName {
			changes["firstName"] = [2]string{target.FirstName, n}
		}
	}
	if req.LastName != nil {
		n := clean(*req.LastName, 60)
		if n == "" {
			return nil, errors.New("last name is required")
		}
		set["last_name"] = n
		if n != target.LastName {
			changes["lastName"] = [2]string{target.LastName, n}
		}
	}
	if req.Position != nil {
		p := clean(*req.Position, maxPositionLen)
		set["position"] = p
		if p != target.Position {
			changes["position"] = [2]string{target.Position, p}
		}
	}
	permsChanged := false
	if req.Preset != "" || req.Permissions != nil {
		perms, err := resolvePermissions(req.Preset, req.Permissions)
		if err != nil {
			return nil, err
		}
		set["permissions"] = perms
		before, after := strings.Join(target.Permissions, ","), strings.Join(perms, ",")
		if before != after {
			permsChanged = true
			changes["permissions"] = [2]string{before, after}
		}
	}
	if len(set) == 0 {
		return nil, errors.New("nothing to update")
	}
	if err := s.users.Update(ctx, oid, set); err != nil {
		return nil, err
	}
	if permsChanged && s.sessions != nil {
		if err := s.sessions.RevokeUserSessions(ctx, oid, "permissions changed"); err != nil {
			return nil, err
		}
	}
	if len(changes) > 0 {
		// Changing what someone may do is a role assignment; renaming them or changing their title is a plain update.
		action := models.AuditUserUpdate
		if permsChanged {
			action = models.AuditRoleAssign
		}
		entry := s.tenantAudit(t, action)
		entry.TargetType, entry.TargetID, entry.TargetLabel = "user", target.ID.Hex(), fmt.Sprintf("%s %s (lgu_staff)", target.FirstName, target.LastName)
		entry.Changes = changes
		s.audit.Log(ctx, actor, entry)
	}
	return s.users.FindByID(ctx, oid)
}

// ResendInvite issues a new link to an account that has not chosen its password yet.
func (s *TenantService) ResendInvite(ctx context.Context, actorID, targetID string) (*models.InviteResult, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(targetID)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	target, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	perm := models.PermUsersInvite
	if models.IsStaffRole(target.Role) {
		perm = models.PermStaffManage
	}
	if err := authorizeRecord(actor, target.TenantID, perm); err != nil {
		return nil, err
	}
	// A Municipal/City Admin's link is the Platform Admin's to reissue.
	if target.Role == models.RoleTenantAdmin && actor.Role != models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	if !target.MustSetPassword {
		return nil, errors.New("this account has already set its password")
	}
	t, err := s.tenants.FindByID(ctx, target.TenantID)
	if err != nil {
		return nil, err
	}
	res := &models.InviteResult{Email: target.Email, Status: "invited", UserID: target.ID.Hex()}
	link, emailed, err := s.invites.Issue(ctx, target, t.Name)
	if err != nil && link == "" {
		return nil, err
	}
	// A resent invitation starts its 30 days again (see ExpireInvites).
	_ = s.users.Update(ctx, target.ID, bson.M{"invite.invited_at": time.Now()})
	if !emailed {
		res.InviteLink = link
		s.revealLink(ctx, target.ID, actor.ID)
		if err != nil {
			res.Error = "email could not be sent; share the link with the person directly"
		}
	}
	return res, nil
}

// RevokeInvite cancels an invitation that has not been accepted: its link stops working and the unused account is removed, so
// the address can be invited again and the seat is free. Same rights as resending; another tenant's invite answers not found.
func (s *TenantService) RevokeInvite(ctx context.Context, actorID, targetID string) error {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return err
	}
	oid, err := bson.ObjectIDFromHex(targetID)
	if err != nil {
		return repository.ErrUserNotFound
	}
	target, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return err
	}
	if actor.Role != models.RoleSuperAdmin && (actor.TenantID.IsZero() || target.TenantID != actor.TenantID) {
		return repository.ErrUserNotFound
	}
	perm := models.PermUsersInvite
	if models.IsStaffRole(target.Role) {
		perm = models.PermStaffManage
	}
	if err := authorize(actor, target.TenantID, perm); err != nil {
		return err
	}
	if target.Role == models.RoleTenantAdmin && actor.Role != models.RoleSuperAdmin {
		return ErrForbidden
	}
	if !target.MustSetPassword {
		return errors.New("this account has already accepted its invitation")
	}
	t, err := s.tenants.FindByID(ctx, target.TenantID)
	if err != nil {
		return err
	}
	_ = s.invites.tokens.DeleteByUserID(ctx, target.ID)
	deleted, err := s.users.DeleteInvited(ctx, target.ID)
	if err != nil {
		return err
	}
	if !deleted {
		return errors.New("this account has already accepted its invitation")
	}
	if holdsSeat(target) {
		s.releaseSeat(ctx, t.ID)
	}
	entry := s.tenantAudit(t, models.AuditInviteRevoke)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "user", target.ID.Hex(), fmt.Sprintf("%s (%s)", target.Email, target.Role)
	s.audit.Log(ctx, actor, entry)
	return nil
}

// inviteOne validates and creates one farmer, buyer or supplier invite inside the caller's tenant.
func (s *TenantService) inviteOne(ctx context.Context, actor *models.User, t *models.Tenant, req models.InviteMemberRequest) (*models.InviteResult, error) {
	email, err := parseEmail(req.Email)
	if err != nil {
		return nil, err
	}
	if !isMemberRole(req.Role) {
		return nil, errors.New("role must be farmer, buyer or supplier")
	}
	first, last := clean(req.FirstName, 60), clean(req.LastName, 60)
	if first == "" || last == "" {
		return nil, errors.New("first name and last name are required")
	}
	// A barangay is a place of the official list inside this municipality: it is stored by its PSGC name and code, not as typed.
	brgy, err := barangayOf(t.MunicipalityCode, clean(req.Barangay, 100))
	if err != nil {
		return nil, err
	}
	// Someone who already registered themselves here and is waiting for approval is approved, not sent a link:
	// a second account for the same e-mail cannot exist, and the person already chose their own password.
	if res, handled, err := s.approveWaiting(ctx, actor, t, email, req.Role); handled {
		return res, err
	}
	invited := newInvitedUser(t, req.Role, email, first, last, "", "", actor.ID)
	if brgy != nil {
		invited.Barangay, invited.BarangayCode = brgy.Name, brgy.Code
	}
	res, err := s.createInvited(ctx, t, invited)
	if err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditUserInvite)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "user", res.UserID, fmt.Sprintf("%s %s (%s)", first, last, req.Role)
	s.audit.Log(ctx, actor, entry)
	return res, nil
}

// approveWaiting handles an invite for an e-mail that already has a pending self-registration in this tenant's
// municipality with the same role: the account is approved through the state machine (one conditional update, so a
// concurrent decision wins or loses cleanly). Any other existing account is left to createInvited's refusal.
func (s *TenantService) approveWaiting(ctx context.Context, actor *models.User, t *models.Tenant, email string, role models.Role) (*models.InviteResult, bool, error) {
	ex, err := s.users.FindByEmail(ctx, email)
	if err != nil || ex.Status != models.StatusPending || ex.Role != role || ex.MunicipalityCode != t.MunicipalityCode || (!ex.TenantID.IsZero() && ex.TenantID != t.ID) {
		return nil, false, nil
	}
	if !ex.TenantID.IsZero() {
		// already attached to this tenant: nothing else to set
	} else if err := s.users.Update(ctx, ex.ID, bson.M{"tenant_id": t.ID}); err != nil {
		return nil, true, err
	}
	won, err := s.users.TransitionStatus(ctx, ex.ID, models.StatusPending, models.StatusApproved, "", time.Now())
	if err != nil {
		return nil, true, err
	}
	if !won {
		return nil, true, errors.New("email already registered")
	}
	if s.decided != nil {
		s.decided(ctx, ex, models.StatusApproved, "")
	}
	entry := s.tenantAudit(t, models.AuditUserApprove)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "user", ex.ID.Hex(), fmt.Sprintf("%s %s (%s)", ex.FirstName, ex.LastName, ex.Role)
	entry.Note = "Approved by an invitation to a waiting registration"
	s.audit.Log(ctx, actor, entry)
	return &models.InviteResult{Email: ex.Email, Status: "approved", UserID: ex.ID.Hex()}, true, nil
}

// InviteMember invites a farmer, buyer or supplier into the caller's tenant.
func (s *TenantService) InviteMember(ctx context.Context, actorID string, req models.InviteMemberRequest) (*models.InviteResult, error) {
	actor, t, err := s.teamActor(ctx, actorID, models.PermUsersInvite)
	if err != nil {
		return nil, err
	}
	return s.inviteOne(ctx, actor, t, req)
}

// BulkInvite invites up to 200 people; each row succeeds or fails on its own.
func (s *TenantService) BulkInvite(ctx context.Context, actorID string, req models.BulkInviteRequest) ([]models.InviteResult, error) {
	actor, t, err := s.teamActor(ctx, actorID, models.PermUsersInvite)
	if err != nil {
		return nil, err
	}
	if len(req.Rows) == 0 {
		return nil, errors.New("no rows to invite")
	}
	if len(req.Rows) > maxBulkInvites {
		return nil, fmt.Errorf("at most %d invites at a time", maxBulkInvites)
	}
	out := make([]models.InviteResult, 0, len(req.Rows))
	for _, row := range req.Rows {
		res, err := s.inviteOne(ctx, actor, t, row)
		if err != nil {
			out = append(out, models.InviteResult{Email: strings.TrimSpace(row.Email), Status: "failed", Error: err.Error()})
			continue
		}
		out = append(out, *res)
	}
	return out, nil
}

// ListInvites lists accounts in the caller's tenant that have not chosen a password yet. Staff with only the
// invite permission see invited farmers, buyers and suppliers; a Municipal/City Admin also sees staff.
func (s *TenantService) ListInvites(ctx context.Context, actorID string) ([]models.User, error) {
	actor, _, err := s.teamActor(ctx, actorID, models.PermUsersInvite)
	if err != nil {
		return nil, err
	}
	roles := []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}
	if actor.Role == models.RoleTenantAdmin {
		roles = append(roles, models.RoleLGUStaff)
	}
	return s.users.FindUsers(ctx, bson.M{"tenant_id": actor.TenantID, "must_set_password": true, "role": bson.M{"$in": roles}})
}

// revealLink records that an invitation link was shown to the inviter (the e-mail could not be sent), who then passes it on by other
// means: the person's e-mail address is not proven by opening it (see AcceptInvite).
func (s *TenantService) revealLink(ctx context.Context, userID, by bson.ObjectID) {
	if err := s.users.Update(ctx, userID, bson.M{"invite.link_revealed_at": time.Now(), "invite.link_revealed_by": by}); err != nil {
		log.Printf("⚠️  could not record that an invite link was revealed: %v", err)
	}
}
