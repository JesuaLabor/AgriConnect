package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/authtoken"
	"github.com/agriconnect/backend/internal/cache"
	"github.com/golang-jwt/jwt/v5"
)

type contextKey string

const (
	contextKeyUserID    contextKey = "userID"
	contextKeyRole      contextKey = "role"
	contextKeySessionID contextKey = "sessionID"
	contextKeyTokenVer  contextKey = "tokenVersion"
)

// Access tokens are issued by this API for this API: the issuer and audience are checked on every request.
const (
	TokenIssuer   = "agriconnect-api"
	TokenAudience = "agriconnect"
)

// UserInfo is what the API needs to know about an account on each request: whether it may still sign in (approved, and for a tenant's
// team the subscription is usable), its token version (bumped when sessions must end), and whether it may only change its password.
type UserInfo struct {
	Active             bool
	TokenVersion       int64
	MustChangePassword bool
	// PrivacyRequired: the person has not accepted the current privacy notice, so they may only read it, accept it and sign out.
	PrivacyRequired bool
}

// UserState looks an account up.
type UserState func(ctx context.Context, userID string) (UserInfo, error)

// SessionLive reports whether a session has been neither revoked nor expired.
type SessionLive func(ctx context.Context, sessionID string) (bool, error)

var (
	userState   UserState
	sessionLive SessionLive
	// shortcut: in-process caches (15 s); a deployment with several API instances needs a shared invalidation channel, because
	// Forget only reaches this process. The worst case without it is the cache TTL.
	stateCache   = cache.New(15*time.Second, time.Minute)
	sessionCache = cache.New(15*time.Second, time.Minute)
)

type userEntry = UserInfo

// SetAuthChecks installs the per-request account and session checks. Without them only the token itself is verified (tests).
func SetAuthChecks(u UserState, s SessionLive) { userState, sessionLive = u, s }

// Forget drops what is cached about a person, so a suspension or a session revocation takes effect at once in this process, and (when a
// broadcast is set) in every other API copy.
func Forget(userID string) {
	stateCache.Delete(userID)
	if broadcast != nil {
		broadcast("user", userID)
	}
}

// ForgetSession drops the cached state of one session (here and, through the broadcast, in the other copies).
func ForgetSession(sessionID string) {
	sessionCache.Delete(sessionID)
	if broadcast != nil {
		broadcast("session", sessionID)
	}
}

var broadcast func(kind, id string)

// SetInvalidationBroadcast tells the other API copies to forget too (kind is "user" or "session"). Without it (one copy, or Redis down)
// another copy keeps its cached view for at most the cache lifetime of 15 s.
func SetInvalidationBroadcast(f func(kind, id string)) { broadcast = f }

// ForgetLocal applies an invalidation that came from another copy: it must not broadcast again.
func ForgetLocal(kind, id string) {
	switch kind {
	case "user":
		stateCache.Delete(id)
	case "session":
		sessionCache.Delete(id)
	}
}

func state(ctx context.Context, userID string, fresh bool) (userEntry, error) {
	if userState == nil {
		return userEntry{Active: true, TokenVersion: -1}, nil
	}
	if v, ok := stateCache.Get(userID); ok && !fresh {
		return v.(userEntry), nil
	}
	e, err := userState(ctx, userID)
	if err != nil {
		return userEntry{}, err
	}
	stateCache.Set(userID, e, 0)
	return e, nil
}

func live(ctx context.Context, sid string, fresh bool) (bool, error) {
	if sessionLive == nil {
		return true, nil
	}
	if v, ok := sessionCache.Get(sid); ok && !fresh {
		return v.(bool), nil
	}
	ok, err := sessionLive(ctx, sid)
	if err != nil {
		return false, err
	}
	sessionCache.Set(sid, ok, 0)
	return ok, nil
}

// identity is what a verified access token says.
type identity struct {
	userID, role, sid string
	tv                int64
}

// verify checks an access token's signature (HS256 only), issuer, audience, expiry and not-before, and that it names a
// session and a token version. Tokens without them (older ones, or the two-step tokens signed with another key) are refused.
func verify(raw, jwtSecret string) (identity, bool) {
	tok, err := jwt.Parse(raw, func(*jwt.Token) (interface{}, error) { return []byte(jwtSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(TokenIssuer), jwt.WithAudience(TokenAudience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !tok.Valid {
		return identity{}, false
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return identity{}, false
	}
	id := identity{}
	id.userID, _ = claims["sub"].(string)
	id.role, _ = claims["role"].(string)
	id.sid, _ = claims["sid"].(string)
	tv, tvOK := claims["tv"].(float64)
	_, nbfOK := claims["nbf"]
	if id.userID == "" || id.sid == "" || !tvOK || !nbfOK {
		return identity{}, false
	}
	id.tv = int64(tv)
	return id, true
}

// check applies the per-request account and session rules to a verified identity.
func (id identity) check(ctx context.Context, fresh bool) (ok bool, st UserInfo, err error) {
	st, err = state(ctx, id.userID, fresh)
	if err != nil {
		return false, st, err
	}
	if !st.Active || (st.TokenVersion >= 0 && st.TokenVersion != id.tv) {
		return false, st, nil
	}
	ok, err = live(ctx, id.sid, fresh)
	return ok, st, err
}

// consentAllowed lists what a person who has not accepted the current privacy notice may still do: see their own account, accept the
// notice, change their password (an account can need both), and the sign-in routes (sessions, sign-out). Everything else answers 403
// until they have.
func consentAllowed(r *http.Request) bool {
	p := r.URL.Path
	return (p == "/api/users/me" && r.Method == http.MethodGet) || (p == "/api/privacy/accept" && r.Method == http.MethodPost) ||
		(p == "/api/users/me/password" && r.Method == http.MethodPut) || strings.HasPrefix(p, "/api/auth/")
}

// passwordChangeAllowed lists what an account that must choose a new password may still do: see its own account, change the password,
// and the sign-in routes (sessions, sign-out, two-step set-up). Everything else answers 403 until it has.
func passwordChangeAllowed(r *http.Request) bool {
	p := r.URL.Path
	return (p == "/api/users/me" && r.Method == http.MethodGet) || (p == "/api/users/me/password" && r.Method == http.MethodPut) || strings.HasPrefix(p, "/api/auth/")
}

func (id identity) into(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, contextKeyUserID, id.userID)
	ctx = context.WithValue(ctx, contextKeyRole, id.role)
	ctx = context.WithValue(ctx, contextKeySessionID, id.sid)
	return context.WithValue(ctx, contextKeyTokenVer, id.tv)
}

// invalidToken answers a bad, expired or revoked access token. The header tells a client that signing in again or refreshing may
// help; other 401s (a wrong password, a wrong code) carry no such header, so a client never retries those.
func invalidToken(w http.ResponseWriter, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	http.Error(w, `{"error":"`+msg+`"}`, http.StatusUnauthorized)
}

// JWTAuth is a middleware that validates the access token in the Authorization header, checks the account and the session, and
// injects the user's ID and role into the request context.
func JWTAuth(jwtSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				http.Error(w, `{"error":"authorization header required"}`, http.StatusUnauthorized)
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
				http.Error(w, `{"error":"invalid authorization format"}`, http.StatusUnauthorized)
				return
			}

			id, ok := verify(parts[1], jwtSecret)
			if !ok {
				invalidToken(w, "invalid or expired token")
				return
			}
			ok, st, err := id.check(r.Context(), false)
			if err != nil {
				http.Error(w, `{"error":"unable to verify account"}`, http.StatusServiceUnavailable)
				return
			}
			if !ok {
				invalidToken(w, "account is not active")
				return
			}
			if st.MustChangePassword && !passwordChangeAllowed(r) {
				http.Error(w, `{"error":"password_change_required"}`, http.StatusForbidden)
				return
			}
			if st.PrivacyRequired && !consentAllowed(r) {
				http.Error(w, `{"error":"privacy_consent_required"}`, http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r.WithContext(id.into(r.Context())))
		})
	}
}

// OptionalJWTAuth identifies the caller when a valid token is sent and otherwise lets the request through as anonymous. It is for public
// pages that show a little more to a signed-in person (their own reactions, a feed without people they blocked); a missing, expired or
// invalid token never causes an error here.
func OptionalJWTAuth(jwtSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
				if id, ok := verify(parts[1], jwtSecret); ok {
					if ok, _, err := id.check(r.Context(), false); err == nil && ok {
						r = r.WithContext(id.into(r.Context()))
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// StillSignedIn re-checks, without the cache, that the request's session and account are still good. Long-lived responses
// (the AI chat stream) use it to stop when a session is revoked.
func StillSignedIn(ctx context.Context) bool {
	id := identity{userID: GetUserID(ctx), sid: GetSessionID(ctx)}
	id.tv, _ = ctx.Value(contextKeyTokenVer).(int64)
	if id.userID == "" || id.sid == "" {
		return false
	}
	ok, _, err := id.check(ctx, true)
	return err == nil && ok
}

// GetSessionID returns the session the request's access token belongs to.
func GetSessionID(ctx context.Context) string {
	v, _ := ctx.Value(contextKeySessionID).(string)
	return v
}

// GetUserID retrieves the authenticated user's ID from the request context.
func GetUserID(ctx context.Context) string {
	v, _ := ctx.Value(contextKeyUserID).(string)
	return v
}

// GetRole retrieves the authenticated user's role from the request context.
func GetRole(ctx context.Context) string {
	v, _ := ctx.Value(contextKeyRole).(string)
	return v
}

const contextKeyEnrollOnly contextKey = "enrollOnly"

// EnrollOrJWT guards the MFA enrollment routes: it accepts the enrollment-only token of a person who must set MFA up before
// they have a session, or an ordinary access token (someone enabling MFA voluntarily). IsEnrollment tells which.
func EnrollOrJWT(jwtSecret string) func(http.Handler) http.Handler {
	jwtAuth := JWTAuth(jwtSecret)
	return func(next http.Handler) http.Handler {
		viaJWT := jwtAuth(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
				if userID, err := authtoken.Parse(jwtSecret, parts[1], authtoken.Enroll); err == nil {
					ctx := context.WithValue(r.Context(), contextKeyUserID, userID)
					ctx = context.WithValue(ctx, contextKeyEnrollOnly, true)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
			viaJWT.ServeHTTP(w, r)
		})
	}
}

// IsEnrollment reports whether the request was authenticated with an enrollment-only token.
func IsEnrollment(ctx context.Context) bool {
	v, _ := ctx.Value(contextKeyEnrollOnly).(bool)
	return v
}
