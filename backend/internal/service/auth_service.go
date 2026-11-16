package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/crypto/bcrypt"
)

// AuthService handles authentication business logic.
type AuthService struct {
	repo           *repository.UserRepository
	resetTokenRepo *repository.ResetTokenRepository
	emailService   *EmailService
	jwtSecret      []byte
	accessTTL      time.Duration
	appBaseURL     string
	audit          *AuditService
	tenants        *repository.TenantRepository // optional; set with SetTenantRepo
	policy         PasswordPolicy               // set with SetPasswordPolicy
	attempts       *repository.LoginAttemptRepository
	limits         LoginLimits
	memberBaseURL  string
	anonymizer     *repository.AnonymizeRepository // set with SetDeletion
	sessions       *repository.SessionRepository
	forgetUser     func(userID string)
	forgetSession  func(sessionID string)
	ring           *secret.Ring // seals TOTP secrets; nil = two-step sign-in unavailable (privileged accounts then cannot sign in)
}

// LoginLimits are the failed sign-ins allowed in one Window, per account (e-mail) and per client address.
type LoginLimits struct {
	Account, IP int
	Window      time.Duration
}

// ErrTooManyAttempts is returned while a key is over its limit; RetryAfter says how long to wait.
type ErrTooManyAttempts struct{ RetryAfter time.Duration }

func (ErrTooManyAttempts) Error() string {
	return "Too many failed sign-in attempts. Please wait a while and try again."
}

// SetLoginAttempts enables failed-sign-in counting and lockout.
func (s *AuthService) SetLoginAttempts(r *repository.LoginAttemptRepository, l LoginLimits) {
	s.attempts, s.limits = r, l
}

// accountKey is the lockout key of a password sign-in: the normalized e-mail, whether or not the account exists.
func accountKey(email string) string {
	k := "acct:" + strings.ToLower(strings.TrimSpace(email))
	if len(k) > 260 {
		k = k[:260]
	}
	return k
}

func ipKey(ctx context.Context) string { return "ip:" + models.AuditMetaFrom(ctx).IP }

// checkAttempts refuses a sign-in while the account or the address is over its limit. It runs before any password work, and
// it is keyed on the e-mail whether or not the account exists, so an unknown e-mail locks exactly like a real one.
func (s *AuthService) checkAttempts(ctx context.Context, acct string) error {
	if s.attempts == nil {
		return nil
	}
	now := time.Now()
	ip := ipKey(ctx)
	for _, k := range []struct {
		key   string
		limit int
	}{{acct, s.limits.Account}, {ip, s.limits.IP}} {
		n, end, err := s.attempts.Count(ctx, k.key, s.limits.Window, now)
		if err != nil {
			return err
		}
		if n >= k.limit {
			return ErrTooManyAttempts{RetryAfter: end.Sub(now)}
		}
	}
	return nil
}

func (s *AuthService) recordFailure(ctx context.Context, acct string) {
	if s.attempts == nil {
		return
	}
	for _, k := range []string{acct, ipKey(ctx)} {
		if _, err := s.attempts.Fail(ctx, k, s.limits.Window, time.Now()); err != nil {
			log.Printf("⚠️  %v", err)
		}
	}
}

// NewAuthService creates a new AuthService.
func NewAuthService(
	repo *repository.UserRepository,
	resetTokenRepo *repository.ResetTokenRepository,
	emailService *EmailService,
	jwtSecret string,
	accessTTL time.Duration,
	appBaseURL string,
	audit *AuditService,
) *AuthService {
	return &AuthService{
		repo:           repo,
		resetTokenRepo: resetTokenRepo,
		emailService:   emailService,
		jwtSecret:      []byte(jwtSecret),
		accessTTL:      accessTTL,
		appBaseURL:     appBaseURL,
		audit:          audit,
	}
}

// SetPasswordPolicy installs the breached-password check (without it only the length and name rules apply).
func (s *AuthService) SetPasswordPolicy(p PasswordPolicy) { s.policy = p }

// SetTenantRepo enables tenant resolution at registration and tenant-status checks at sign-in.
func (s *AuthService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }

// isPrivileged reports whether the role is audited for sign-in and password events.
func isPrivileged(r models.Role) bool {
	return models.IsStaffRole(r) || r == models.RoleSuperAdmin
}

// MigrateUserStatus gives accounts without a status the approved status (see UserRepository.ApproveLegacyStatus); run at start.
func (s *AuthService) MigrateUserStatus(ctx context.Context) (int64, error) {
	return s.repo.ApproveLegacyStatus(ctx)
}

// tenantUsable reports whether u may sign in as far as its tenant is concerned. Only the tenant's own team
// (admins and staff) is blocked by a suspended or cancelled tenant; farmers, buyers and suppliers keep the
// marketplace. A staff account with no tenant fails closed.
func (s *AuthService) tenantUsable(ctx context.Context, u *models.User) (bool, error) {
	if !models.IsStaffRole(u.Role) || s.tenants == nil {
		return true, nil
	}
	if u.TenantID.IsZero() {
		return false, nil
	}
	t, err := s.tenants.FindByID(ctx, u.TenantID)
	if errors.Is(err, repository.ErrTenantNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t.Usable(time.Now()), nil
}

// AccountActive is the check behind every authenticated request (see middleware.SetAccountActive): the
// account is approved and, for a tenant's team, the tenant subscription is usable.
func (s *AuthService) AccountActive(ctx context.Context, userID string) (bool, error) {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return false, nil
	}
	u, err := s.repo.FindByID(ctx, id)
	if errors.Is(err, repository.ErrUserNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if u.Status != models.StatusApproved || u.MustSetPassword {
		return false, nil
	}
	return s.tenantUsable(ctx, u)
}

// logAuth records an auth event for a privileged account; other roles are not audited.
func (s *AuthService) logAuth(ctx context.Context, u *models.User, action, outcome, note string) {
	if !isPrivileged(u.Role) {
		return
	}
	s.audit.Log(ctx, u, models.AuditEntry{
		Action:       action,
		TargetType:   "session",
		TargetID:     u.ID.Hex(),
		TargetLabel:  u.Email,
		Region:       u.Region,
		Province:     u.Province,
		Municipality: u.Municipality,
		Outcome:      outcome,
		Note:         note,
	})
}

// Register creates a new user account and returns an AuthResponse.
func (s *AuthService) Register(ctx context.Context, req models.RegisterRequest) (*models.AuthResponse, error) {
	// Validate inputs
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" {
		return nil, errors.New("email is required")
	}
	if _, err := mail.ParseAddress(req.Email); err != nil {
		return nil, errors.New("invalid email address")
	}
	// Platform Admin is only created by SeedSuperAdmin; a tenant's admins and staff are created by the
	// Platform Admin and the Municipal/City Admin (see TenantService), never by self-registration.
	if !models.IsValidRole(req.Role) || req.Role == models.RoleSuperAdmin {
		return nil, errors.New("invalid role")
	}
	if models.IsStaffRole(req.Role) {
		return nil, errors.New("staff accounts are created by your municipality's administrator")
	}
	if req.FirstName == "" || req.LastName == "" {
		return nil, errors.New("first name and last name are required")
	}
	if err := s.policy.Check(ctx, req.Role, req.Password, req.Email, req.FirstName, req.LastName); err != nil {
		return nil, err
	}

	// Determine status and verification
	status := models.StatusPending
	isVerified := false

	// Hash password
	hashed, err := HashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user := &models.User{
		Email:      req.Email,
		Password:   hashed,
		Role:       req.Role,
		FirstName:  req.FirstName,
		LastName:   req.LastName,
		Status:     status,
		IsVerified: isVerified,
		Privacy:    consentFrom(ctx),
	}
	// The place is chosen from the PSGC list and brings its official names and codes.
	loc, err := locate(req.LocationCode)
	if err != nil {
		return nil, err
	}
	applyLocation(user, loc)
	// An address that already has an account gets the same answer as a new one ("pending approval"), after the same work (the password
	// was hashed and the place checked above), so neither the message nor the time tells a stranger which addresses have accounts. The
	// owner of the address is told by e-mail instead. (The unique index is case-sensitive; the address is lower-cased above.)
	if existing, err := s.repo.FindByEmail(ctx, req.Email); err == nil {
		return s.duplicateSignUp(ctx, existing, user), nil
	}
	// Attach the account to the subscribing municipality of the place they chose (if there is one), so its
	// staff can approve them. Accounts for places with no tenant wait in the Platform Admin's queue.
	if s.tenants != nil && user.MunicipalityCode != "" {
		if t, err := s.tenants.FindByMunicipalityCode(ctx, user.MunicipalityCode); err == nil {
			user.TenantID = t.ID
		}
	}

	if err := s.repo.Create(ctx, user); err != nil {
		if errors.Is(err, repository.ErrDuplicateEmail) { // two sign-ups at the same moment
			if existing, ferr := s.repo.FindByEmail(ctx, req.Email); ferr == nil {
				return s.duplicateSignUp(ctx, existing, user), nil
			}
		}
		return nil, err
	}

	// Fetch the created user to get the generated ID
	created, err := s.repo.FindByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}

	// If pending approval, return response without token
	if created.Status != models.StatusApproved {
		created.FillDerived()
		return &models.AuthResponse{Token: "", User: *created}, nil
	}

	access, refresh, err := s.newSession(ctx, created)
	if err != nil {
		return nil, err
	}

	created.FillDerived()
	return &models.AuthResponse{Token: access, User: *created, RefreshToken: refresh}, nil
}

// touchLogin records the sign-in time for the Platform Admin's activity counts; a failure is only logged.
func (s *AuthService) touchLogin(ctx context.Context, id bson.ObjectID) {
	if err := s.repo.TouchLogin(context.WithoutCancel(ctx), id, time.Now()); err != nil {
		log.Printf("⚠️  %v", err)
	}
}

// Login authenticates a user and returns a JWT if approved.
func (s *AuthService) Login(ctx context.Context, req models.LoginRequest) (*models.AuthResponse, error) {
	if req.Email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}

	if err := s.checkAttempts(ctx, accountKey(req.Email)); err != nil {
		var tooMany ErrTooManyAttempts
		if errors.As(err, &tooMany) { // a refusal for a real privileged account is recorded; an unknown e-mail never is
			if u, uerr := s.repo.FindByEmail(ctx, req.Email); uerr == nil {
				s.logAuth(ctx, u, models.AuditAuthLockout, models.AuditOutcomeDenied, "too many failed sign-ins")
			}
		}
		return nil, err
	}

	user, err := s.repo.FindByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			burnPassword(req.Password)
			s.recordFailure(ctx, accountKey(req.Email))
			return nil, errors.New("invalid email or password")
		}
		return nil, err
	}

	if !CheckPassword(req.Password, user.Password) {
		s.recordFailure(ctx, accountKey(req.Email))
		s.logAuth(ctx, user, models.AuditLoginFailed, models.AuditOutcomeFailed, "invalid password")
		return nil, errors.New("invalid email or password")
	}

	if s.attempts != nil {
		_ = s.attempts.Clear(ctx, accountKey(req.Email), s.limits.Window, time.Now())
	}
	if needsRehash(user.Password) {
		if h, err := HashPassword(req.Password); err == nil {
			if err := s.repo.Update(ctx, user.ID, map[string]interface{}{"password": h}); err != nil {
				log.Printf("⚠️  could not upgrade a password hash: %v", err)
			}
		}
	}

	// Check status
	if user.Status != models.StatusApproved {
		s.logAuth(ctx, user, models.AuditLoginFailed, models.AuditOutcomeFailed, "account status: "+user.Status)
	}
	if user.Status == models.StatusPending {
		if s.approvalsPaused(ctx, user) {
			return nil, errors.New("Your municipality's AgriConnect subscription is paused, so approvals are paused too. Your registration is kept and will be reviewed when it resumes.")
		}
		return nil, errors.New("Your account is pending approval by your municipality's LGU staff.")
	}

	if user.Status == models.StatusRejected {
		if user.StatusReason != "" {
			return nil, errors.New("Your account registration request was not approved. Reason: " + user.StatusReason)
		}
		return nil, errors.New("Your account registration request has been rejected.")
	}
	if user.Status == models.StatusDeactivated && user.AnonymizedAt != nil {
		return nil, errors.New("This account was deleted.")
	}
	if user.Status == models.StatusDeactivated && user.DeletionRequestedAt != nil {
		return nil, errors.New("Your account is closed and will be deleted on " + user.DeletionRequestedAt.Add(deletionGrace).In(phtZone).Format("2 January 2006") + ". To keep it, open the link in the e-mail we sent you when you asked for the deletion.")
	}
	if user.Status == models.StatusDeactivated {
		return nil, errors.New("Your account has been deactivated. Please contact your municipality if this is a mistake.")
	}

	if user.Status == models.StatusSuspended {
		return nil, errors.New("Your account has been suspended. Please contact your LGU or the platform administrator.")
	}
	if user.Status != models.StatusApproved { // an unknown or empty status is never active (the per-request check says the same)
		return nil, errors.New("Your account is not active. Please contact your municipality.")
	}

	if user.MustSetPassword {
		return nil, errors.New("Please set your password using the invitation link we emailed you.")
	}
	if ok, err := s.tenantUsable(ctx, user); err != nil {
		return nil, err
	} else if !ok {
		s.logAuth(ctx, user, models.AuditLoginFailed, models.AuditOutcomeFailed, "tenant not active")
		return nil, errors.New("Your municipality's AgriConnect subscription is not active. Please contact your administrator.")
	}

	return s.session(ctx, user)
}

// AcceptInvite lets an invited person choose their own password with the emailed single-use link, then
// signs them in.
func (s *AuthService) AcceptInvite(ctx context.Context, rawToken, password string) (*models.AuthResponse, error) {
	if rawToken == "" {
		return nil, errors.New("invite token is required")
	}
	tok, err := s.resetTokenRepo.FindByToken(ctx, repository.HashToken(rawToken), models.TokenPurposeInvite)
	if err != nil {
		return nil, errors.New("this invitation link is invalid or has expired")
	}
	user, err := s.repo.FindByID(ctx, tok.UserID)
	if err != nil || user.Status != models.StatusApproved {
		return nil, errors.New("this invitation link is invalid or has expired")
	}
	if ok, err := s.tenantUsable(ctx, user); err != nil {
		return nil, err
	} else if !ok {
		return nil, errors.New("Your municipality's AgriConnect subscription is not active. Please contact your administrator.")
	}
	if err := s.policy.Check(ctx, user.Role, password, user.Email, user.FirstName, user.LastName); err != nil {
		return nil, err
	}

	hashed, err := HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	// Claiming the link is the single-use gate: of two simultaneous requests only one gets past it.
	if _, err := s.resetTokenRepo.Claim(ctx, repository.HashToken(rawToken), models.TokenPurposeInvite); err != nil {
		return nil, errors.New("this invitation link is invalid or has expired")
	}
	set := map[string]interface{}{"password": hashed, "must_set_password": false, "invite.accepted_at": time.Now()}
	// An emailed link proves the person controls the address. A link that was shown to the inviter and passed on some other way does
	// not: the account works, but the address stays unverified until the person opens the link we e-mail them now.
	needsVerify := user.Invite != nil && user.Invite.LinkRevealedAt != nil
	if c := consentFrom(ctx); c != nil {
		set["privacy"] = *c
	}
	if needsVerify {
		set["email_unverified"] = true
	}
	if err := s.repo.Update(ctx, user.ID, set); err != nil {
		s.resetTokenRepo.Release(ctx, tok.ID)
		return nil, fmt.Errorf("set password: %w", err)
	}
	if err := s.RevokeUserSessions(ctx, user.ID, "invitation accepted"); err != nil {
		log.Printf("⚠️  %v", err)
	}
	_ = s.resetTokenRepo.DeleteByPurpose(ctx, user.ID, models.TokenPurposeInvite)

	updated, err := s.repo.FindByID(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if needsVerify {
		s.issueVerification(ctx, updated)
	}
	s.audit.Log(ctx, updated, models.AuditEntry{
		Action:       models.AuditInviteAccept,
		TargetType:   "user",
		TargetID:     updated.ID.Hex(),
		TargetLabel:  updated.Email,
		Region:       updated.Region,
		Province:     updated.Province,
		Municipality: updated.Municipality,
	})
	return s.session(ctx, updated)
}

// SeedSuperAdmin creates the first Platform Admin from the environment, and only the first: when any Platform Admin exists it does
// nothing (an existing account's password is never touched, whatever the environment says now). The new account must choose its own
// password on first sign-in (MustChangePassword) and, like every Platform Admin, set up two-step sign-in. It reports whether it created one.
func (s *AuthService) SeedSuperAdmin(ctx context.Context, email, password string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return false, nil
	}
	if n, err := s.repo.Count(ctx, bson.M{"role": models.RoleSuperAdmin}); err != nil || n > 0 {
		return false, err
	}

	hashed, err := HashPassword(password)
	if err != nil {
		return false, fmt.Errorf("seed super admin hash: %w", err)
	}

	admin := &models.User{
		Email:              email,
		Password:           hashed,
		Role:               models.RoleSuperAdmin,
		FirstName:          "Super",
		LastName:           "Admin",
		Region:             "Central Office",
		Status:             models.StatusApproved,
		IsVerified:         true,
		MustChangePassword: true,
	}

	if err := s.repo.Create(ctx, admin); err != nil {
		if errors.Is(err, repository.ErrDuplicateEmail) {
			return false, nil
		}
		return false, fmt.Errorf("seed super admin insert: %w", err)
	}

	s.audit.Log(ctx, nil, models.AuditEntry{
		Action:      models.AuditSeedAdmin,
		ActorName:   "system",
		ActorRole:   "system",
		TargetType:  "user",
		TargetLabel: email,
	})
	return true, nil
}

// HashPassword hashes a plaintext password using bcrypt.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(bytes), err
}

// CheckPassword compares a plaintext password with a bcrypt hash.
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// ForgotPassword generates a reset token, stores its hash, and emails the raw token link.
// Always returns nil so the handler can respond with a generic 200 (prevents email enumeration).
func (s *AuthService) ForgotPassword(ctx context.Context, email string) error {
	// At most 3 reset e-mails an hour to one address, so nobody can fill a mailbox through us. Over the limit the answer is the same
	// as for an unknown address (the handler always says "if an account exists...").
	if s.attempts != nil {
		if n, err := s.attempts.Fail(ctx, "reset:"+strings.ToLower(strings.TrimSpace(email)), time.Hour, time.Now()); err == nil && n > 3 {
			return nil
		}
	}

	user, err := s.repo.FindByEmail(ctx, email)
	if err != nil {
		// User not found — silently succeed to prevent enumeration.
		log.Printf("⚠️  ForgotPassword: no user for an unknown email (silent success)\n") // the address itself is not logged
		return nil
	}

	// Clean up any previous reset links (an invitation or a verification link of the same person is not touched)
	_ = s.resetTokenRepo.DeleteByPurpose(ctx, user.ID, models.TokenPurposeReset)

	// Generate a cryptographically-secure random token (32 bytes → 64 hex chars)
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return fmt.Errorf("generate random token: %w", err)
	}
	rawToken := hex.EncodeToString(rawBytes)
	tokenHash := repository.HashToken(rawToken)

	tok := &models.PasswordResetToken{
		UserID:    user.ID,
		Token:     tokenHash,
		ExpiresAt: time.Now().Add(30 * time.Minute),
		Used:      false,
	}

	if err := s.resetTokenRepo.Create(ctx, tok); err != nil {
		return fmt.Errorf("store reset token: %w", err)
	}

	// Build the reset link with the raw (unhashed) token
	resetLink := fmt.Sprintf("%s/reset-password?token=%s", s.appBaseURL, rawToken)
	toName := user.FirstName
	if toName == "" {
		toName = user.Email
	}

	if err := s.emailService.SendPasswordResetEmail(user.Email, toName, resetLink); err != nil {
		log.Printf("❌ Failed to send a reset email (user %s): %v\n", user.ID.Hex(), err)
		return fmt.Errorf("send reset email: %w", err)
	}

	return nil
}

// ResetPassword validates a reset token and updates the user's password.
func (s *AuthService) ResetPassword(ctx context.Context, rawToken, newPassword string) error {
	if rawToken == "" {
		return errors.New("reset token is required")
	}
	tokenHash := repository.HashToken(rawToken)

	tok, err := s.resetTokenRepo.FindByToken(ctx, tokenHash, models.TokenPurposeReset)
	if err != nil {
		return errors.New("reset token is invalid or has expired")
	}

	user, err := s.repo.FindByID(ctx, tok.UserID)
	if err != nil {
		return errors.New("reset token is invalid or has expired")
	}
	if err := s.policy.Check(ctx, user.Role, newPassword, user.Email, user.FirstName, user.LastName); err != nil {
		return err
	}

	// Hash the new password
	hashed, err := HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}

	// Claiming the link is the single-use gate: of two simultaneous requests only one gets past it.
	if _, err := s.resetTokenRepo.Claim(ctx, tokenHash, models.TokenPurposeReset); err != nil {
		return errors.New("reset token is invalid or has expired")
	}
	if err := s.repo.Update(ctx, tok.UserID, map[string]interface{}{
		"password":             hashed,
		"must_set_password":    false, // choosing a password by reset also completes an unaccepted invite
		"must_change_password": false,
	}); err != nil {
		s.resetTokenRepo.Release(ctx, tok.ID)
		return fmt.Errorf("update password: %w", err)
	}
	if err := s.RevokeUserSessions(ctx, tok.UserID, "password reset"); err != nil {
		log.Printf("⚠️  %v", err)
	}
	if err := s.emailService.SendPasswordChangedEmail(user.Email, user.FirstName); err != nil {
		log.Printf("⚠️  password-changed notice not sent: %v", err)
	}

	if u, err := s.repo.FindByID(ctx, tok.UserID); err == nil {
		s.logAuth(ctx, u, models.AuditPasswordReset, models.AuditOutcomeSuccess, "")
	}

	// Clean up remaining reset links for this user
	_ = s.resetTokenRepo.DeleteByPurpose(ctx, tok.UserID, models.TokenPurposeReset)

	return nil
}

// approvalsPaused reports whether the municipality a pending person registered in cannot review registrations right now (its
// subscription is suspended or cancelled).
func (s *AuthService) approvalsPaused(ctx context.Context, u *models.User) bool {
	if s.tenants == nil || u.TenantID.IsZero() {
		return false
	}
	t, err := s.tenants.FindByID(ctx, u.TenantID)
	return err == nil && !t.Usable(time.Now())
}

// SetMemberBaseURL sets where members open the links we e-mail them (the phone app); staff and admins use the web app's address.
func (s *AuthService) SetMemberBaseURL(u string) { s.memberBaseURL = u }

// issueVerification e-mails a one-time link that proves the person controls their address. A failure is logged, not fatal: the person
// can ask for another from their profile later.
func (s *AuthService) issueVerification(ctx context.Context, u *models.User) {
	raw, err := newRefreshToken() // 32 random bytes, URL-safe
	if err != nil {
		log.Printf("⚠️  %v", err)
		return
	}
	_ = s.resetTokenRepo.DeleteByPurpose(ctx, u.ID, models.TokenPurposeVerify)
	if err := s.resetTokenRepo.Create(ctx, &models.PasswordResetToken{UserID: u.ID, Token: repository.HashToken(raw), ExpiresAt: time.Now().Add(7 * 24 * time.Hour), Purpose: models.TokenPurposeVerify}); err != nil {
		log.Printf("⚠️  %v", err)
		return
	}
	base := s.appBaseURL
	if !models.IsStaffRole(u.Role) && s.memberBaseURL != "" {
		base = s.memberBaseURL
	}
	if err := s.emailService.SendAccountNotice(u.Email, u.FirstName, "Confirm your e-mail address",
		fmt.Sprintf("Please confirm that this is your e-mail address by opening %s/verify-email?token=%s. The link works once and expires in 7 days.", base, raw)); err != nil {
		log.Printf("⚠️  could not send the verification e-mail: %v", err)
	}
}

// VerifyEmail confirms the address with the one-time link e-mailed to it.
func (s *AuthService) VerifyEmail(ctx context.Context, rawToken string) error {
	tok, err := s.resetTokenRepo.Claim(ctx, repository.HashToken(rawToken), models.TokenPurposeVerify)
	if err != nil {
		return errors.New("this confirmation link is invalid or has expired")
	}
	if err := s.repo.Unset(ctx, tok.UserID, "email_unverified"); err != nil {
		s.resetTokenRepo.Release(ctx, tok.ID)
		return err
	}
	if u, err := s.repo.FindByID(ctx, tok.UserID); err == nil {
		s.logAuth(ctx, u, models.AuditEmailVerify, models.AuditOutcomeSuccess, "e-mail address confirmed")
	}
	return nil
}

// duplicateSignUp answers a sign-up for an address that already has an account exactly like a new sign-up (pending approval, no session,
// nothing stored) and e-mails the owner once a day that someone tried, with the way to sign in or reset the password.
func (s *AuthService) duplicateSignUp(ctx context.Context, existing, attempt *models.User) *models.AuthResponse {
	const window = 24 * time.Hour
	key := "dupsignup:" + strings.ToLower(existing.Email)
	send := true
	if s.attempts != nil {
		if n, _, err := s.attempts.Count(ctx, key, window, time.Now()); err == nil && n >= 1 {
			send = false
		} else if err == nil {
			_, _ = s.attempts.Fail(ctx, key, window, time.Now())
		}
	}
	if send {
		base := s.appBaseURL
		if !models.IsStaffRole(existing.Role) && s.memberBaseURL != "" {
			base = s.memberBaseURL
		}
		msg := "Someone entered your e-mail address to register for AgriConnect. You already have an account: sign in at " + base + "/login, or choose \"Forgot password\" there if you cannot remember the password. If it was not you, nothing needs to be done and your account is untouched."
		if err := s.emailService.SendAccountNotice(existing.Email, existing.FirstName, "Someone tried to register with your e-mail address", msg); err != nil {
			log.Printf("⚠️  could not send the duplicate sign-up notice: %v", err)
		}
	}
	shown := *attempt
	shown.Status, shown.IsVerified = models.StatusPending, false
	shown.FillDerived()
	return &models.AuthResponse{Token: "", User: shown}
}
