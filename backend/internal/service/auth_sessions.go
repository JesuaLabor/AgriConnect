package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/golang-jwt/jwt/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Refresh-token lifetimes: members stay signed in for two weeks, the people who run a municipality (and the Platform Admin) for 12 hours.
const (
	memberRefreshLifetime = 14 * 24 * time.Hour
	teamRefreshLifetime   = 12 * time.Hour
	defaultAccessTTL      = 10 * time.Minute
	maxAccessTTL          = 120 * time.Minute
)

// ErrInvalidRefresh answers a refresh or sign-out with a token that is unknown, expired, revoked or replayed.
var ErrInvalidRefresh = errors.New("your session ended; sign in again")

// ErrSessionNotOwned is returned for a session id that is not the caller's (it looks the same as an unknown one).
var ErrSessionNotOwned = errors.New("session not found")

// SessionRevoker is what other services need to end a person's sessions after a password, status or permission change.
type SessionRevoker interface {
	RevokeUserSessions(ctx context.Context, userID bson.ObjectID, reason string) error
}

// RefreshLifetime is how long a session lasts for a role.
func RefreshLifetime(r models.Role) time.Duration {
	if isGovernanceRole(r) {
		return teamRefreshLifetime
	}
	return memberRefreshLifetime
}

// SetSessions enables sessions: refresh tokens are kept in repo and access tokens last accessTTL (clamped to 1 to 120 minutes).
func (s *AuthService) SetSessions(repo *repository.SessionRepository, accessTTL time.Duration) {
	if accessTTL < time.Minute {
		accessTTL = defaultAccessTTL
	}
	if accessTTL > maxAccessTTL {
		accessTTL = maxAccessTTL
	}
	s.sessions, s.accessTTL = repo, accessTTL
}

// SetRevokeHooks lets the process drop its cached view of a person or a session when they change (see middleware.Forget).
func (s *AuthService) SetRevokeHooks(user func(userID string), session func(sessionID string)) {
	s.forgetUser, s.forgetSession = user, session
}

func hashRefresh(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newRefreshToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// accessToken signs a short-lived access token for a session. tid is information for the client; authorization always uses the stored account.
func (s *AuthService) accessToken(u *models.User, sid string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"iss": middleware.TokenIssuer, "aud": middleware.TokenAudience,
		"sub": u.ID.Hex(), "role": string(u.Role), "sid": sid, "tv": u.TokenVersion,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(s.accessTTL).Unix(),
	}
	if !u.TenantID.IsZero() {
		claims["tid"] = u.TenantID.Hex()
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

// deviceLabel turns a user agent into something a person recognises ("Chrome on Windows").
func deviceLabel(ua string) string {
	l := strings.ToLower(ua)
	browser := "Browser"
	for _, b := range [][2]string{{"edg/", "Edge"}, {"opr/", "Opera"}, {"firefox", "Firefox"}, {"chrome", "Chrome"}, {"safari", "Safari"}} {
		if strings.Contains(l, b[0]) {
			browser = b[1]
			break
		}
	}
	os := "an unknown device"
	for _, o := range [][2]string{{"android", "Android"}, {"iphone", "iPhone"}, {"ipad", "iPad"}, {"windows", "Windows"}, {"mac os", "macOS"}, {"linux", "Linux"}} {
		if strings.Contains(l, o[0]) {
			os = o[1]
			break
		}
	}
	return browser + " on " + os
}

// newSession starts a session for a person who has just proven who they are, and returns the access and refresh tokens.
func (s *AuthService) newSession(ctx context.Context, u *models.User) (access, refresh string, err error) {
	refresh, err = newRefreshToken()
	if err != nil {
		return "", "", err
	}
	meta := models.AuditMetaFrom(ctx)
	now := time.Now()
	sess := &models.Session{
		UserID: u.ID, TenantID: u.TenantID, TokenHash: hashRefresh(refresh), TokenVersion: u.TokenVersion,
		CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(RefreshLifetime(u.Role)),
		IP: meta.IP, UserAgent: clip(meta.UserAgent, 200), Device: deviceLabel(meta.UserAgent),
	}
	if err := s.sessions.Create(ctx, sess); err != nil {
		return "", "", err
	}
	access, err = s.accessToken(u, sess.ID.Hex())
	return access, refresh, err
}

// StartSession signs a person in on this device without a password check (after they changed their password, which ended every session).
func (s *AuthService) StartSession(ctx context.Context, userID string) (*models.AuthResponse, error) {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, ErrInvalidRefresh
	}
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, ErrInvalidRefresh
	}
	access, refresh, err := s.newSession(ctx, u)
	if err != nil {
		return nil, err
	}
	u.FillDerived()
	return &models.AuthResponse{Token: access, User: *u, RefreshToken: refresh}, nil
}

// Refresh exchanges a refresh token for a new access token and a new refresh token. A replaced token that is presented again
// revokes the session (and is audited) unless it was replaced seconds ago, which is two tabs refreshing together: that gets an
// access token but no new refresh token.
func (s *AuthService) Refresh(ctx context.Context, raw string) (*models.AuthResponse, error) {
	if raw == "" {
		return nil, ErrInvalidRefresh
	}
	newRaw, err := newRefreshToken()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	sess, graced, err := s.sessions.Rotate(ctx, hashRefresh(raw), hashRefresh(newRaw), now)
	if err != nil {
		if errors.Is(err, repository.ErrTokenReused) {
			if s.forgetSession != nil {
				s.forgetSession(sess.ID.Hex())
			}
			if u, uerr := s.repo.FindByID(ctx, sess.UserID); uerr == nil {
				s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditRefreshReuse, TargetType: "session", TargetID: sess.ID.Hex(), TargetLabel: u.Email,
					Region: u.Region, Province: u.Province, Municipality: u.Municipality, Outcome: models.AuditOutcomeFailed, Note: "a replaced refresh token was used again; the session was revoked"})
			}
		}
		return nil, ErrInvalidRefresh
	}
	u, err := s.repo.FindByID(ctx, sess.UserID)
	if err != nil {
		return nil, ErrInvalidRefresh
	}
	info, err := s.UserState(ctx, u.ID.Hex())
	if err != nil {
		return nil, err
	}
	if !info.Active || u.TokenVersion != sess.TokenVersion {
		_ = s.sessions.Revoke(ctx, sess.ID, "account changed", now)
		return nil, ErrInvalidRefresh
	}
	access, err := s.accessToken(u, sess.ID.Hex())
	if err != nil {
		return nil, err
	}
	resp := &models.AuthResponse{Token: access, User: *u}
	if !graced {
		resp.RefreshToken = newRaw
	}
	return resp, nil
}

// Logout ends the session named by the refresh token. Without a token (or an unknown one) it does nothing: the access token is
// not enough to end a session, so one tab signing out cannot end another device's.
func (s *AuthService) Logout(ctx context.Context, raw string) {
	if raw == "" {
		return
	}
	sess, err := s.sessions.RevokeByHash(ctx, hashRefresh(raw), "signed out", time.Now())
	if err != nil {
		log.Printf("⚠️  %v", err)
		return
	}
	if sess != nil && s.forgetSession != nil {
		s.forgetSession(sess.ID.Hex())
	}
}

// RevokeUserSessions ends every session of a person at once: their token version goes up (so access tokens stop working) and
// all their refresh tokens are revoked. Call it after a password change or reset, MFA being turned off, a suspension and a
// change of permissions.
func (s *AuthService) RevokeUserSessions(ctx context.Context, userID bson.ObjectID, reason string) error {
	if err := s.repo.BumpTokenVersion(ctx, userID); err != nil {
		return err
	}
	if err := s.sessions.RevokeAllForUser(ctx, userID, bson.NilObjectID, reason, time.Now()); err != nil {
		return err
	}
	if s.forgetUser != nil {
		s.forgetUser(userID.Hex())
	}
	return nil
}

// UserState is the per-request account check: may the account still sign in, which token version is current, and must it choose a new
// password first.
func (s *AuthService) UserState(ctx context.Context, userID string) (middleware.UserInfo, error) {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return middleware.UserInfo{}, nil
	}
	u, err := s.repo.FindByID(ctx, id)
	if errors.Is(err, repository.ErrUserNotFound) {
		return middleware.UserInfo{}, nil
	}
	if err != nil {
		return middleware.UserInfo{}, err
	}
	u.FillDerived()
	info := middleware.UserInfo{TokenVersion: u.TokenVersion, MustChangePassword: u.MustChangePassword, PrivacyRequired: u.PrivacyRequired}
	if u.Status != models.StatusApproved || u.MustSetPassword {
		return info, nil
	}
	info.Active, err = s.tenantUsable(ctx, u)
	return info, err
}

// SessionLive reports whether a session is neither revoked nor expired.
func (s *AuthService) SessionLive(ctx context.Context, sessionID string) (bool, error) {
	id, err := bson.ObjectIDFromHex(sessionID)
	if err != nil {
		return false, nil
	}
	return s.sessions.Live(ctx, id, time.Now())
}

// ListSessions returns the person's live sessions; current marks the one making the request.
func (s *AuthService) ListSessions(ctx context.Context, userID, currentSID string) ([]models.SessionInfo, error) {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return nil, ErrInvalidRefresh
	}
	list, err := s.sessions.ListLive(ctx, id, time.Now())
	if err != nil {
		return nil, err
	}
	out := make([]models.SessionInfo, 0, len(list))
	for _, x := range list {
		out = append(out, models.SessionInfo{ID: x.ID.Hex(), Device: x.Device, IP: x.IP, CreatedAt: x.CreatedAt, LastUsedAt: x.LastUsedAt, Current: x.ID.Hex() == currentSID})
	}
	return out, nil
}

// RevokeSession signs one of the person's own sessions out; another person's id looks like an unknown one.
func (s *AuthService) RevokeSession(ctx context.Context, userID, sessionID string) error {
	uid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return ErrSessionNotOwned
	}
	sid, err := bson.ObjectIDFromHex(sessionID)
	if err != nil {
		return ErrSessionNotOwned
	}
	if _, err := s.sessions.FindOwned(ctx, sid, uid); err != nil {
		if errors.Is(err, repository.ErrSessionNotFound) {
			return ErrSessionNotOwned
		}
		return err
	}
	if err := s.sessions.Revoke(ctx, sid, "signed out from another device", time.Now()); err != nil {
		return err
	}
	if u, err := s.repo.FindByID(ctx, uid); err == nil {
		s.logAuth(ctx, u, models.AuditSessionRevoke, models.AuditOutcomeSuccess, "a device was signed out")
	}
	if s.forgetSession != nil {
		s.forgetSession(sessionID)
	}
	return nil
}

// RevokeOtherSessions signs the person out everywhere except the session making the request.
func (s *AuthService) RevokeOtherSessions(ctx context.Context, userID, currentSID string) error {
	uid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return ErrSessionNotOwned
	}
	keep, _ := bson.ObjectIDFromHex(currentSID)
	list, _ := s.sessions.ListLive(ctx, uid, time.Now())
	if err := s.sessions.RevokeAllForUser(ctx, uid, keep, "signed out from another device", time.Now()); err != nil {
		return err
	}
	if u, err := s.repo.FindByID(ctx, uid); err == nil {
		s.logAuth(ctx, u, models.AuditSessionsRevokeOthers, models.AuditOutcomeSuccess, "every other device was signed out")
	}
	if s.forgetSession != nil {
		for _, x := range list {
			if x.ID != keep {
				s.forgetSession(x.ID.Hex())
			}
		}
	}
	return nil
}
