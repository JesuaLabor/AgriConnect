package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// TenantType is what kind of local government the tenant is.
type TenantType string

const (
	TenantMunicipality TenantType = "municipality"
	TenantCity         TenantType = "city"
)

// Tenant subscription statuses. A trial past TrialEndsAt behaves as suspended (see EffectiveStatus).
const (
	TenantTrial     = "trial"
	TenantActive    = "active"
	TenantSuspended = "suspended"
	TenantCancelled = "cancelled"
)

// ValidTenantStatus lists the statuses a Platform Admin may set.
var ValidTenantStatus = map[string]bool{TenantTrial: true, TenantActive: true, TenantSuspended: true, TenantCancelled: true}

// TenantContact is the municipality's contact person for the subscription.
type TenantContact struct {
	Name  string `bson:"name,omitempty"  json:"name,omitempty"`
	Email string `bson:"email,omitempty" json:"email,omitempty"`
	Phone string `bson:"phone,omitempty" json:"phone,omitempty"`
}

// Tenant is one subscribing municipality or city. Governance data (staff, approvals, programs,
// prices, audit) is isolated per tenant; the marketplace stays platform-wide.
type Tenant struct {
	ID           bson.ObjectID `bson:"_id,omitempty"          json:"id"`
	Name         string        `bson:"name"                   json:"name"`
	Type         TenantType    `bson:"type"                   json:"type"`
	Region       string        `bson:"region"                 json:"region"`
	Province     string        `bson:"province,omitempty"     json:"province,omitempty"`
	Municipality string        `bson:"municipality"           json:"municipality"`
	// PlaceCodes identify the place in the PSGC; one tenant may exist per municipality or city code.
	PlaceCodes `bson:",inline"`
	Status     string `bson:"status"                 json:"status"`
	Plan       string `bson:"plan,omitempty"         json:"plan,omitempty"` // display label; the plan itself is Subscription.PlanCode
	SeatLimit  int    `bson:"seat_limit"             json:"seatLimit"`      // staff seats incl. the tenant admin; 0 = unlimited
	// SeatsUsed counts the seats taken (see holdsSeat): reserved and released with one atomic update, recounted by the daily job. Internal.
	SeatsUsed   int           `bson:"seats_used" json:"-"`
	TrialEndsAt *time.Time    `bson:"trial_ends_at,omitempty" json:"trialEndsAt,omitempty"`
	ActivatedAt *time.Time    `bson:"activated_at,omitempty" json:"activatedAt,omitempty"`
	SuspendedAt *time.Time    `bson:"suspended_at,omitempty" json:"suspendedAt,omitempty"`
	Contact     TenantContact `bson:"contact"                json:"contact"`
	// Subscription is billing data; it never reaches the tenant's staff (the Platform Admin and the tenant admin read it
	// through the billing endpoints).
	Subscription `bson:",inline" json:"-"`
	// AIDisabled is the Platform Admin's switch for the AI assistant of this tenant. Only the platform endpoint writes it, so
	// a tenant admin saving their own AI settings cannot clear it.
	AIDisabled bool `bson:"ai_disabled,omitempty" json:"-"`
	// FarmTargetDays is how many days a sent farm should wait for a decision at most (0 = DefaultFarmTargetDays). Only the tenant admin sets it.
	FarmTargetDays int           `bson:"farm_target_days,omitempty" json:"-"`
	CreatedBy      bson.ObjectID `bson:"created_by,omitempty"   json:"createdBy,omitempty"`
	CreatedAt      time.Time     `bson:"created_at"             json:"createdAt"`
	UpdatedAt      time.Time     `bson:"updated_at"             json:"updatedAt"`
}

// Subscription is a tenant's billing arrangement. PlanCode empty means no plan has been assigned yet.
type Subscription struct {
	PlanCode         string     `bson:"plan_code,omitempty"          json:"planCode,omitempty"`
	BillingCycle     string     `bson:"billing_cycle,omitempty"      json:"billingCycle,omitempty"`
	CurrentPeriodEnd *time.Time `bson:"current_period_end,omitempty" json:"currentPeriodEnd,omitempty"`
	// PaymentTermsDays is how long after issue an invoice is due (default 30).
	PaymentTermsDays int    `bson:"payment_terms_days,omitempty" json:"paymentTermsDays,omitempty"`
	BillingEmail     string `bson:"billing_email,omitempty"      json:"billingEmail,omitempty"`
	// PriceOverrideCentavos replaces the plan's base price for this tenant (a negotiated price); nil = the plan's.
	PriceOverrideCentavos *int64 `bson:"price_override_centavos,omitempty" json:"priceOverrideCentavos,omitempty"`
	DiscountPercent       int    `bson:"discount_percent,omitempty"        json:"discountPercent,omitempty"`
	DiscountNote          string `bson:"discount_note,omitempty"           json:"discountNote,omitempty"`
	// IntendedPlanCode is the plan a pilot tenant is shown a price for.
	IntendedPlanCode string `bson:"intended_plan_code,omitempty" json:"intendedPlanCode,omitempty"`
	// RemindersSent records the trial reminders already sent (keyed by kind and trial end date).
	RemindersSent map[string]time.Time `bson:"reminders_sent,omitempty" json:"-"`
}

// IsPilot reports whether the tenant is on the free pilot.
func (s Subscription) IsPilot() bool { return s.PlanCode == PlanPilot }

// EffectiveStatus is the status that is enforced: a trial that has ended counts as suspended.
func (t *Tenant) EffectiveStatus(now time.Time) string {
	if t.Status == TenantTrial && t.TrialEndsAt != nil && now.After(*t.TrialEndsAt) {
		return TenantSuspended
	}
	return t.Status
}

// Usable reports whether the tenant's staff may use the platform (active, or a running trial).
func (t *Tenant) Usable(now time.Time) bool {
	s := t.EffectiveStatus(now)
	return s == TenantActive || s == TenantTrial
}

// TenantAdminInput is the person who becomes the tenant's first Municipal/City Admin.
type TenantAdminInput struct {
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Position  string `json:"position,omitempty"`
}

// CreateTenantRequest is the JSON body for POST /api/platform/tenants.
type CreateTenantRequest struct {
	Name         string            `json:"name"`
	Type         TenantType        `json:"type"`
	Region       string            `json:"region"`
	Province     string            `json:"province"`
	Municipality string            `json:"municipality"`
	LocationCode string            `json:"locationCode,omitempty"` // PSGC code of the city or municipality; fills the names
	Plan         string            `json:"plan"`
	SeatLimit    int               `json:"seatLimit"`
	Status       string            `json:"status"`    // "trial" (default) or "active"
	TrialDays    int               `json:"trialDays"` // default 30
	Contact      TenantContact     `json:"contact"`
	Admin        *TenantAdminInput `json:"admin,omitempty"`
}

// UpdateTenantRequest is the JSON body for PUT /api/platform/tenants/{id}. Nil fields are left unchanged.
type UpdateTenantRequest struct {
	Name            *string        `json:"name,omitempty"`
	Plan            *string        `json:"plan,omitempty"`
	SeatLimit       *int           `json:"seatLimit,omitempty"`
	ExtendTrialDays *int           `json:"extendTrialDays,omitempty"`
	Contact         *TenantContact `json:"contact,omitempty"`
}

// TenantStatusRequest is the JSON body for PUT /api/platform/tenants/{id}/status.
type TenantStatusRequest struct {
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// TenantSummary is a tenant with the counts the Platform Admin list needs.
type TenantSummary struct {
	Tenant
	EffectiveStatus string `json:"effectiveStatus"`
	StaffCount      int64  `json:"staffCount"`  // tenant admins + staff that may log in
	MemberCount     int64  `json:"memberCount"` // farmers, buyers, suppliers
	PendingCount    int64  `json:"pendingCount"`
	AdminEmail      string `json:"adminEmail,omitempty"`
	// Subscription is shown to the Platform Admin only (TenantMe never carries it).
	Subscription Subscription `json:"subscription"`
	AIDisabled   bool         `json:"aiDisabled"`
}

// TenantMe is what a tenant user sees about their own tenant (GET /api/tenant/me).
type TenantMe struct {
	Tenant          Tenant   `json:"tenant"`
	EffectiveStatus string   `json:"effectiveStatus"`
	SeatsUsed       int64    `json:"seatsUsed"`
	Permissions     []string `json:"permissions"`
}

// CreateStaffRequest is the JSON body for POST /api/tenant/staff.
type CreateStaffRequest struct {
	Email       string   `json:"email"`
	FirstName   string   `json:"firstName"`
	LastName    string   `json:"lastName"`
	Position    string   `json:"position,omitempty"`
	Preset      string   `json:"preset,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// UpdateStaffRequest is the JSON body for PUT /api/tenant/staff/{id}.
type UpdateStaffRequest struct {
	FirstName   *string  `json:"firstName,omitempty"`
	LastName    *string  `json:"lastName,omitempty"`
	Position    *string  `json:"position,omitempty"` // empty string clears it
	Preset      string   `json:"preset,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// InviteMemberRequest is one invited farmer, buyer or supplier.
type InviteMemberRequest struct {
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Role      Role   `json:"role"`
	Barangay  string `json:"barangay,omitempty"`
}

// BulkInviteRequest is the JSON body for POST /api/tenant/invites/bulk.
type BulkInviteRequest struct {
	Rows []InviteMemberRequest `json:"rows"`
}

// InviteResult reports what happened to one invite. InviteLink is set only when no email could be sent.
type InviteResult struct {
	Email      string `json:"email"`
	Status     string `json:"status"` // "invited", "approved" (a waiting registration was approved, no link) or "failed"
	Error      string `json:"error,omitempty"`
	UserID     string `json:"userId,omitempty"`
	InviteLink string `json:"inviteLink,omitempty"`
}

// AcceptInviteRequest is the JSON body for POST /api/auth/accept-invite.
type AcceptInviteRequest struct {
	Token         string `json:"token"`
	Password      string `json:"password"`
	AcceptPrivacy bool   `json:"acceptPrivacy"` // must be true
}

// Invite job states.
const (
	InviteJobQueued  = "queued"
	InviteJobRunning = "running"
	InviteJobDone    = "done"
)

// InviteJob is a bulk invitation that runs in the background and survives a restart. It never holds an invitation
// link: a person whose e-mail could not be sent gets their link through Resend, which is audited.
type InviteJob struct {
	ID          bson.ObjectID         `bson:"_id,omitempty"  json:"id"`
	TenantID    bson.ObjectID         `bson:"tenant_id"      json:"-"`
	ActorID     bson.ObjectID         `bson:"actor_id"       json:"-"`
	Rows        []InviteMemberRequest `bson:"rows"           json:"-"`
	Results     []InviteResult        `bson:"results"        json:"results"`
	State       string                `bson:"state"          json:"state"`
	HeartbeatAt time.Time             `bson:"heartbeat_at"   json:"-"`
	CreatedAt   time.Time             `bson:"created_at"     json:"createdAt"`
	Total       int                   `bson:"total"          json:"total"`
}

// DefaultFarmTargetDays is the verifiers' turnaround target when the municipality has not chosen one; the allowed range is 1 to MaxFarmTargetDays.
const (
	DefaultFarmTargetDays = 5
	MaxFarmTargetDays     = 30
)

// FarmTarget is the tenant's turnaround target in days.
func (t *Tenant) FarmTarget() int {
	if t.FarmTargetDays <= 0 {
		return DefaultFarmTargetDays
	}
	return t.FarmTargetDays
}
