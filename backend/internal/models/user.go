package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Role represents the user's role in the system.
type Role string

const (
	RoleFarmer   Role = "farmer"
	RoleBuyer    Role = "buyer"
	RoleSupplier Role = "supplier"
	RoleLGUStaff Role = "lgu_staff"
	// RoleTenantAdmin is the Municipal / City Admin of one tenant. RoleSuperAdmin is the Platform Admin; the
	// stored value stays "super_admin" so existing accounts and tokens keep working (the UI says Platform Admin).
	RoleTenantAdmin Role = "tenant_admin"
	RoleSuperAdmin  Role = "super_admin"
)

// User account approval status constants.
const (
	StatusPending   = "pending"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusSuspended = "suspended"
	// StatusDeactivated is an account that left (a staff member who moved on, a member who asked to go): it cannot sign in and holds
	// no seat. A deactivated account can be reactivated. "Active" is the stored value "approved"; "invited" is approved with MustSetPassword.
	StatusDeactivated = "deactivated"
)

// ValidRoles is the set of all accepted role values.
var ValidRoles = map[Role]bool{
	RoleFarmer:      true,
	RoleBuyer:       true,
	RoleSupplier:    true,
	RoleLGUStaff:    true,
	RoleTenantAdmin: true,
	RoleSuperAdmin:  true,
}

// IsValidRole checks whether a given role string is valid.
func IsValidRole(r Role) bool {
	return ValidRoles[r]
}

// User represents a user account in the system.
type User struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Email        string        `bson:"email"         json:"email"`
	Password     string        `bson:"password"      json:"-"`
	Role         Role          `bson:"role"          json:"role"`
	FirstName    string        `bson:"first_name"    json:"firstName"`
	LastName     string        `bson:"last_name"     json:"lastName"`
	Phone        string        `bson:"phone,omitempty"        json:"phone,omitempty"`
	Region       string        `bson:"region,omitempty"       json:"region,omitempty"`
	Province     string        `bson:"province,omitempty"     json:"province,omitempty"`
	Municipality string        `bson:"municipality,omitempty" json:"municipality,omitempty"`
	Barangay     string        `bson:"barangay,omitempty"     json:"barangay,omitempty"`
	// PlaceCodes are the PSGC codes of the place above.
	PlaceCodes `bson:",inline"`
	Address    string `bson:"address,omitempty"      json:"address,omitempty"`
	PhotoURL   string `bson:"photo_url,omitempty"     json:"photoUrl,omitempty"`
	// Profile is what the member wrote about themselves for the community profile page (see PublicProfile for what others see).
	Profile *UserProfile `bson:"profile,omitempty" json:"-"`
	// Payment & Payout receiving accounts
	GCashNumber     string `bson:"gcash_number,omitempty"     json:"gcashNumber,omitempty"`
	GCashName       string `bson:"gcash_name,omitempty"       json:"gcashName,omitempty"`
	GCashQrURL      string `bson:"gcash_qr_url,omitempty"     json:"gcashQrUrl,omitempty"`
	MayaNumber      string `bson:"maya_number,omitempty"      json:"mayaNumber,omitempty"`
	MayaName        string `bson:"maya_name,omitempty"        json:"mayaName,omitempty"`
	MayaQrURL       string `bson:"maya_qr_url,omitempty"      json:"mayaQrUrl,omitempty"`
	BankName        string `bson:"bank_name,omitempty"        json:"bankName,omitempty"`
	BankAccountNo   string `bson:"bank_account_no,omitempty"  json:"bankAccountNo,omitempty"`
	BankAccountName string `bson:"bank_account_name,omitempty" json:"bankAccountName,omitempty"`
	BankQrURL       string `bson:"bank_qr_url,omitempty"       json:"bankQrUrl,omitempty"`

	// Multi-tenant fields. TenantID is zero for the Platform Admin and for members not (yet) attached to a tenant.
	TenantID    bson.ObjectID `bson:"tenant_id,omitempty"        json:"tenantId,omitzero"`
	Permissions []string      `bson:"permissions,omitempty"     json:"permissions,omitempty"` // LGU staff only
	// Position is the person's job title in the LGU (for example "Municipal Agriculturist"). It is a label only:
	// it never grants access; Permissions do. Staff and municipal admins only.
	Position        string        `bson:"position,omitempty"        json:"position,omitempty"`
	CreatedBy       bson.ObjectID `bson:"created_by,omitempty"       json:"-"`
	MustSetPassword bool          `bson:"must_set_password,omitempty" json:"mustSetPassword,omitempty"` // invited, has not chosen a password yet
	// MustChangePassword is set on an account whose password someone else knows (the first Platform Admin, whose password came from the
	// environment; a break-glass reset): the account can only change its password until it does (middleware.JWTAuth).
	MustChangePassword bool `bson:"must_change_password,omitempty" json:"mustChangePassword,omitempty"`

	// LastLoginAt is when the person last signed in (accounts from before it was recorded have none). Internal: only
	// the Platform Admin's activity counts use it.
	LastLoginAt *time.Time `bson:"last_login_at,omitempty" json:"-"`

	// TokenVersion goes up whenever the person's sessions must end (password reset or change). Tokens carry it in a later release.
	TokenVersion int64 `bson:"token_version,omitempty" json:"-"`

	// Invite records how an invited account came to be (who invited, when, whether the link was shown to the inviter). Internal.
	Invite *InviteInfo `bson:"invite,omitempty" json:"-"`
	// EmailUnverified is set when the person accepted an invitation whose link had been revealed to the inviter (the e-mail was not
	// delivered), so control of the address is not proven until they open the verification link sent to it.
	// DeletionRequestedAt starts the grace period of a deletion the person asked for; AnonymizedAt is set when their data was removed.
	DeletionRequestedAt *time.Time `bson:"deletion_requested_at,omitempty" json:"-"`
	AnonymizedAt        *time.Time `bson:"anonymized_at,omitempty"         json:"-"`
	EmailUnverified     bool       `bson:"email_unverified,omitempty" json:"emailUnverified,omitempty"`

	// Privacy is the privacy-notice consent; PrivacyRequired is derived (see FillDerived): the person has not accepted the current version.
	Privacy         *PrivacyConsent `bson:"privacy,omitempty" json:"-"`
	PrivacyRequired bool            `bson:"-"                 json:"privacyRequired,omitempty"`

	// MFA is the person's two-step sign-in set-up (internal).
	MFA *MFASettings `bson:"mfa,omitempty" json:"-"`

	// AIConsent is a member's acceptance of the AI assistant notice. Internal: never sent to clients.
	AIConsent *AIConsent `bson:"ai_consent,omitempty" json:"-"`

	// StatusReason is why the last status change happened (shown to a rejected person); StatusChangedAt is when.
	StatusReason    string     `bson:"status_reason,omitempty"     json:"-"`
	StatusChangedAt *time.Time `bson:"status_changed_at,omitempty" json:"-"`

	IsVerified bool      `bson:"is_verified"             json:"isVerified"`
	Status     string    `bson:"status"                  json:"status"`
	CreatedAt  time.Time `bson:"created_at"              json:"createdAt"`
	UpdatedAt  time.Time `bson:"updated_at"              json:"updatedAt"`
}

// InviteInfo is the history of an invitation.
type InviteInfo struct {
	InvitedBy      bson.ObjectID `bson:"invited_by,omitempty"`
	InvitedAt      time.Time     `bson:"invited_at"`
	AcceptedAt     *time.Time    `bson:"accepted_at,omitempty"`
	LinkRevealedAt *time.Time    `bson:"link_revealed_at,omitempty"` // the e-mail could not be sent and the link was shown to the inviter
	LinkRevealedBy bson.ObjectID `bson:"link_revealed_by,omitempty"`
}

// RegisterRequest is the JSON body for POST /api/auth/register.
type RegisterRequest struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	Role         Role   `json:"role"`
	FirstName    string `json:"firstName"`
	LastName     string `json:"lastName"`
	Region       string `json:"region,omitempty"`
	Province     string `json:"province,omitempty"`
	Municipality string `json:"municipality,omitempty"`
	Barangay     string `json:"barangay,omitempty"`
	// LocationCode is the PSGC code of the most specific place chosen; when set, the server fills the names and
	// codes of every level from it and ignores the names above.
	LocationCode string `json:"locationCode,omitempty"`
	// AcceptPrivacy must be true: the person has read and accepted the privacy notice.
	AcceptPrivacy bool `json:"acceptPrivacy"`
}

// LoginRequest is the JSON body for POST /api/auth/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// AuthResponse is returned after successful login or registration.
type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
	// RefreshToken is set by the service and moved into an httpOnly cookie by the handler; it reaches the body only for the native app.
	RefreshToken string `json:"refreshToken,omitempty"`
	// Two-step sign-in. With MFARequired the password was right but there is no session yet: send the code with the
	// ChallengeToken to /api/auth/mfa/verify. With EnrollmentRequired the person must first set MFA up using EnrollmentToken
	// (it works on the enrollment routes only). Token is empty in both cases.
	MFARequired        bool   `json:"mfaRequired,omitempty"`
	ChallengeToken     string `json:"challengeToken,omitempty"`
	EnrollmentRequired bool   `json:"enrollmentRequired,omitempty"`
	EnrollmentToken    string `json:"enrollmentToken,omitempty"`
}

// UpdateProfileRequest is the JSON body for PUT /api/users/me.
type UpdateProfileRequest struct {
	FirstName    *string `json:"firstName,omitempty"`
	LastName     *string `json:"lastName,omitempty"`
	Phone        *string `json:"phone,omitempty"`
	Region       *string `json:"region,omitempty"`
	Province     *string `json:"province,omitempty"`
	Municipality *string `json:"municipality,omitempty"`
	Barangay     *string `json:"barangay,omitempty"`
	LocationCode *string `json:"locationCode,omitempty"` // see RegisterRequest
	Address      *string `json:"address,omitempty"`
	// Position is only applied to a Municipal/City Admin editing their own profile.
	Position *string `json:"position,omitempty"`

	// Payment receiving account updates
	GCashNumber     *string `json:"gcashNumber,omitempty"`
	GCashName       *string `json:"gcashName,omitempty"`
	GCashQrURL      *string `json:"gcashQrUrl,omitempty"`
	MayaNumber      *string `json:"mayaNumber,omitempty"`
	MayaName        *string `json:"mayaName,omitempty"`
	MayaQrURL       *string `json:"mayaQrUrl,omitempty"`
	BankName        *string `json:"bankName,omitempty"`
	BankAccountNo   *string `json:"bankAccountNo,omitempty"`
	BankAccountName *string `json:"bankAccountName,omitempty"`
	BankQrURL       *string `json:"bankQrUrl,omitempty"`
}

// ChangePasswordRequest is the JSON body for PUT /api/users/me/password.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// ErrorResponse is a standard error payload.
type ErrorResponse struct {
	Error string `json:"error"`
	// RequestID names the request in the server's log and audit trail: a person reporting a problem quotes it.
	RequestID string `json:"requestId,omitempty"`
}

// PublicUserProfile contains non-sensitive public seller/farmer details and payment accounts.
type PublicUserProfile struct {
	ID              string `json:"id"`
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	Role            Role   `json:"role"`
	Position        string `json:"position,omitempty"`
	Phone           string `json:"phone,omitempty"`
	Region          string `json:"region,omitempty"`
	Province        string `json:"province,omitempty"`
	Municipality    string `json:"municipality,omitempty"`
	Barangay        string `json:"barangay,omitempty"`
	Address         string `json:"address,omitempty"`
	GCashNumber     string `json:"gcashNumber,omitempty"`
	GCashName       string `json:"gcashName,omitempty"`
	GCashQrURL      string `json:"gcashQrUrl,omitempty"`
	MayaNumber      string `json:"mayaNumber,omitempty"`
	MayaName        string `json:"mayaName,omitempty"`
	MayaQrURL       string `json:"mayaQrUrl,omitempty"`
	BankName        string `json:"bankName,omitempty"`
	BankAccountNo   string `json:"bankAccountNo,omitempty"`
	BankAccountName string `json:"bankAccountName,omitempty"`
	BankQrURL       string `json:"bankQrUrl,omitempty"`
	// Which payment methods the person accepts. Always sent, so a buyer can choose a method at checkout without seeing the numbers.
	HasGCash bool `json:"hasGcash"`
	HasMaya  bool `json:"hasMaya"`
	HasBank  bool `json:"hasBank"`
}

// PrivacyConsent records that a person accepted the privacy notice: which version, when, and from which address. Internal: never sent to clients.
type PrivacyConsent struct {
	Version int       `bson:"version"`
	At      time.Time `bson:"at"`
	IP      string    `bson:"ip,omitempty"`
}

// PrivacyCurrent is the notice version people must have accepted (set from the privacy package at start-up).
var PrivacyCurrent = 1

// FillDerived sets the fields computed from stored ones, before a user is sent to a client.
func (u *User) FillDerived() {
	u.PrivacyRequired = u.Privacy == nil || u.Privacy.Version < PrivacyCurrent
}
