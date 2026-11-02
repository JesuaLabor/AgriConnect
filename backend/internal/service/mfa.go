package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/authtoken"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	totpPeriod       = 30
	challengeTTL     = 5 * time.Minute
	enrollTTL        = 15 * time.Minute
	recoveryCodeLen  = 10
	recoveryCodeKept = 10
	mfaIssuer        = "AgriConnect"
)

// Errors of the two-step sign-in. The messages are for the person.
var (
	ErrMFAInvalid     = errors.New("that code is not correct")
	ErrMFAUnavailable = errors.New("two-step sign-in is not available on this server")
	ErrMFARequired    = errors.New("two-step sign-in is required for your role and cannot be turned off")
)

// SetMFA enables two-step sign-in: TOTP secrets are sealed with ring (a person's secret is bound to their id).
func (s *AuthService) SetMFA(ring *secret.Ring) { s.ring = ring }

// mfaRequired reports whether the account must use two-step sign-in: the Platform Admin, a Municipal/City Admin, and staff who
// can approve or invite people, manage staff, or use the AI assistant (whose connection holds a paid key). Others may opt in.
func mfaRequired(u *models.User) bool {
	switch u.Role {
	case models.RoleSuperAdmin, models.RoleTenantAdmin:
		return true
	case models.RoleLGUStaff:
		for _, p := range []string{models.PermUsersApprove, models.PermUsersInvite, models.PermStaffManage, models.PermAIUse} {
			if models.HasPermission(u, p) {
				return true
			}
		}
	}
	return false
}

func mfaOn(u *models.User) bool { return u.MFA != nil && u.MFA.Enabled && u.MFA.Secret != nil }

// session ends a successful password check: a full session, or the next step (a code, or enrolling) when the account needs MFA.
func (s *AuthService) session(ctx context.Context, user *models.User) (*models.AuthResponse, error) {
	secretKey := string(s.jwtSecret)
	if mfaOn(user) {
		tok, err := authtoken.Issue(secretKey, user.ID.Hex(), authtoken.Challenge, challengeTTL)
		if err != nil {
			return nil, err
		}
		return &models.AuthResponse{MFARequired: true, ChallengeToken: tok}, nil
	}
	if mfaRequired(user) {
		if s.ring == nil {
			return nil, ErrMFAUnavailable // fail closed: a privileged account never gets a session without its second step
		}
		tok, err := authtoken.Issue(secretKey, user.ID.Hex(), authtoken.Enroll, enrollTTL)
		if err != nil {
			return nil, err
		}
		return &models.AuthResponse{EnrollmentRequired: true, EnrollmentToken: tok}, nil
	}
	return s.fullSession(ctx, user)
}

func (s *AuthService) fullSession(ctx context.Context, user *models.User) (*models.AuthResponse, error) {
	access, refresh, err := s.newSession(ctx, user)
	if err != nil {
		return nil, err
	}
	s.touchLogin(ctx, user.ID)
	s.logAuth(ctx, user, models.AuditLogin, models.AuditOutcomeSuccess, "")
	user.FillDerived()
	return &models.AuthResponse{Token: access, User: *user, RefreshToken: refresh}, nil
}

func totpAAD(id bson.ObjectID) string { return "totp:" + id.Hex() }

func (s *AuthService) seal(id bson.ObjectID, plain string) (models.SealedValue, error) {
	if s.ring == nil {
		return models.SealedValue{}, ErrMFAUnavailable
	}
	v, err := s.ring.Seal([]byte(plain), totpAAD(id))
	return models.SealedValue{Ciphertext: v.Ciphertext, Nonce: v.Nonce, Version: v.Version}, err
}

func (s *AuthService) open(id bson.ObjectID, v *models.SealedValue) (string, error) {
	if s.ring == nil || v == nil {
		return "", ErrMFAUnavailable
	}
	b, err := s.ring.Open(secret.Sealed{Ciphertext: v.Ciphertext, Nonce: v.Nonce, Version: v.Version}, totpAAD(id))
	return string(b), err
}

// matchTOTP returns the 30-second step a code belongs to, trying the previous, current and next step one at a time so the
// matched step is known (replay protection stores it).
func matchTOTP(secretB32, code string, now time.Time) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	base := now.Unix() / totpPeriod
	for _, d := range []int64{0, -1, 1} {
		step := base + d
		ok, err := totp.ValidateCustom(code, secretB32, time.Unix(step*totpPeriod, 0), totp.ValidateOpts{Period: totpPeriod, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && ok {
			return step, true
		}
	}
	return 0, false
}

func hashRecovery(code string) string {
	n := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	sum := sha256.Sum256([]byte(n))
	return hex.EncodeToString(sum[:])
}

// newRecoveryCodes returns plain codes ("abcde-fghjk") and their hashes.
func newRecoveryCodes() (plain, hashes []string, err error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no look-alike characters
	for i := 0; i < recoveryCodeKept; i++ {
		b := make([]byte, recoveryCodeLen)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		for j := range b {
			b[j] = alphabet[int(b[j])%len(alphabet)]
		}
		c := string(b[:5]) + "-" + string(b[5:])
		plain = append(plain, c)
		hashes = append(hashes, hashRecovery(c))
	}
	return plain, hashes, nil
}

func (s *AuthService) mfaUser(ctx context.Context, userID string) (*models.User, error) {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, errors.New("invalid or expired token")
	}
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.New("invalid or expired token")
	}
	if ok, err := s.AccountActive(ctx, userID); err != nil || !ok {
		return nil, errors.New("invalid or expired token")
	}
	return u, nil
}

// MFASetup starts enrollment: a new secret is stored unconfirmed and shown as text, otpauth address and QR code.
func (s *AuthService) MFASetup(ctx context.Context, userID string) (*models.MFASetupResponse, error) {
	u, err := s.mfaUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if mfaOn(u) {
		return nil, repository.ErrMFAAlreadyOn
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: mfaIssuer, AccountName: u.Email, Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	if err != nil {
		return nil, fmt.Errorf("generate secret: %w", err)
	}
	sealed, err := s.seal(u.ID, key.Secret())
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetMFAPending(ctx, u.ID, sealed); err != nil {
		return nil, err
	}
	img, err := key.Image(220, 220)
	if err != nil {
		return nil, fmt.Errorf("draw qr code: %w", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &models.MFASetupResponse{Secret: key.Secret(), OtpauthURL: key.URL(), QRCode: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}, nil
}

// MFAEnable confirms enrollment with a code from the authenticator app and returns the recovery codes (shown once).
func (s *AuthService) MFAEnable(ctx context.Context, userID, code string) ([]string, *models.User, error) {
	u, err := s.mfaUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	acct := "mfa:" + u.ID.Hex()
	if err := s.checkAttempts(ctx, acct); err != nil {
		return nil, nil, err
	}
	if mfaOn(u) {
		return nil, nil, repository.ErrMFAAlreadyOn
	}
	if u.MFA == nil || u.MFA.Pending == nil {
		return nil, nil, errors.New("start the set-up first")
	}
	secretB32, err := s.open(u.ID, u.MFA.Pending)
	if err != nil {
		return nil, nil, err
	}
	step, ok := matchTOTP(secretB32, code, time.Now())
	if !ok {
		s.recordFailure(ctx, acct)
		return nil, nil, ErrMFAInvalid
	}
	plain, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, nil, err
	}
	done, err := s.repo.EnableMFA(ctx, u.ID, *u.MFA.Pending, step, hashes)
	if err != nil {
		return nil, nil, err
	}
	if !done {
		return nil, nil, repository.ErrMFAAlreadyOn
	}
	s.logAuth(ctx, u, models.AuditMFAEnable, models.AuditOutcomeSuccess, "")
	return plain, u, nil
}

// CompleteEnrollment signs a person in right after they enrolled (their enrollment token was the sign-in step).
func (s *AuthService) CompleteEnrollment(ctx context.Context, u *models.User) (*models.AuthResponse, error) {
	return s.fullSession(ctx, u)
}

// MFAVerify is the second sign-in step: the challenge token from the password step plus a code or a recovery code.
func (s *AuthService) MFAVerify(ctx context.Context, req models.MFAVerifyRequest) (*models.AuthResponse, error) {
	userID, err := authtoken.Parse(string(s.jwtSecret), req.ChallengeToken, authtoken.Challenge)
	if err != nil {
		return nil, errors.New("your sign-in expired; sign in again")
	}
	acct := "mfa:" + userID
	if err := s.checkAttempts(ctx, acct); err != nil {
		return nil, err
	}
	u, err := s.mfaUser(ctx, userID)
	if err != nil {
		return nil, errors.New("your sign-in expired; sign in again")
	}
	if !mfaOn(u) {
		return nil, errors.New("your sign-in expired; sign in again")
	}
	if err := s.checkSecondFactor(ctx, u, req.Code, req.RecoveryCode); err != nil {
		if errors.Is(err, ErrMFAInvalid) {
			s.recordFailure(ctx, acct)
			s.logAuth(ctx, u, models.AuditLoginFailed, models.AuditOutcomeFailed, "invalid second step")
		}
		return nil, err
	}
	if s.attempts != nil {
		_ = s.attempts.Clear(ctx, acct, s.limits.Window, time.Now())
	}
	return s.fullSession(ctx, u)
}

// checkSecondFactor accepts a TOTP code (once per 30-second step) or an unused recovery code (spent atomically).
func (s *AuthService) checkSecondFactor(ctx context.Context, u *models.User, code, recovery string) error {
	if strings.TrimSpace(recovery) != "" {
		spent, err := s.repo.SpendRecoveryCode(ctx, u.ID, hashRecovery(recovery))
		if err != nil {
			return err
		}
		if !spent {
			return ErrMFAInvalid
		}
		s.logAuth(ctx, u, models.AuditMFARecovery, models.AuditOutcomeSuccess, "")
		return nil
	}
	secretB32, err := s.open(u.ID, u.MFA.Secret)
	if err != nil {
		log.Printf("⚠️  could not open a TOTP secret: %v", err)
		return ErrMFAUnavailable
	}
	step, ok := matchTOTP(secretB32, code, time.Now())
	if !ok {
		return ErrMFAInvalid
	}
	fresh, err := s.repo.AdvanceTOTPStep(ctx, u.ID, step)
	if err != nil {
		return err
	}
	if !fresh {
		return ErrMFAInvalid // the same code, or an older one, used again
	}
	return nil
}

// MFADisable turns MFA off for an account that is allowed to (not for a role that requires it). It needs the password and a code.
func (s *AuthService) MFADisable(ctx context.Context, userID string, req models.MFACodeRequest) error {
	u, err := s.mfaUser(ctx, userID)
	if err != nil {
		return err
	}
	if mfaRequired(u) {
		return ErrMFARequired
	}
	acct := "mfa:" + u.ID.Hex()
	if err := s.checkAttempts(ctx, acct); err != nil {
		return err
	}
	if !mfaOn(u) {
		return nil
	}
	if !CheckPassword(req.Password, u.Password) {
		s.recordFailure(ctx, acct)
		return errors.New("current password is incorrect")
	}
	if err := s.checkSecondFactor(ctx, u, req.Code, req.RecoveryCode); err != nil {
		if errors.Is(err, ErrMFAInvalid) {
			s.recordFailure(ctx, acct)
		}
		return err
	}
	if err := s.repo.DisableMFA(ctx, u.ID); err != nil {
		return err
	}
	if err := s.RevokeUserSessions(ctx, u.ID, "two-step sign-in turned off"); err != nil {
		log.Printf("⚠️  %v", err)
	}
	s.logAuth(ctx, u, models.AuditMFADisable, models.AuditOutcomeSuccess, "")
	return nil
}

// MFAStatus describes where the signed-in person stands.
func (s *AuthService) MFAStatus(ctx context.Context, userID string) (*models.MFAStatus, error) {
	u, err := s.mfaUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	st := &models.MFAStatus{Enabled: mfaOn(u), Required: mfaRequired(u)}
	if st.Enabled {
		st.RecoveryCodes = len(u.MFA.Recovery)
	}
	return st, nil
}

// UserByID loads the account behind an authenticated request (for the enrollment handler).
func (s *AuthService) UserByID(ctx context.Context, userID string) (*models.User, error) {
	return s.mfaUser(ctx, userID)
}
