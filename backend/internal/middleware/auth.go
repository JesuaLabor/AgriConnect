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
	contextKeyUserID contextKey = "userID"
	contextKeyRole   contextKey = "role"
)

// AccountActive reports whether the user may still use the API (status approved).
type AccountActive func(ctx context.Context, userID string) (bool, error)

var (
	accountActive AccountActive
	statusCache   = cache.New(15*time.Second, time.Minute)
)

// SetAccountActive installs the account-status check used by JWTAuth. Without it, only the
// token signature is verified. Status changes take effect within the 15s cache TTL.
func SetAccountActive(f AccountActive) { accountActive = f }

func isActive(ctx context.Context, userID string) (bool, error) {
	if accountActive == nil {
		return true, nil
	}
	if v, ok := statusCache.Get(userID); ok {
		return v.(bool), nil
	}
	ok, err := accountActive(ctx, userID)
	if err != nil {
		return false, err
	}
	statusCache.Set(userID, ok, 0)
	return ok, nil
}

// JWTAuth is a middleware that validates JWT tokens from the Authorization header
// and injects the user's ID and role into the request context.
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

			tokenStr := parts[1]
			token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, jwt.ErrSignatureInvalid
				}
				return []byte(jwtSecret), nil
			})

			if err != nil || !token.Valid {
				http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
				return
			}

			claims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				http.Error(w, `{"error":"invalid token claims"}`, http.StatusUnauthorized)
				return
			}

			userID, _ := claims["sub"].(string)
			role, _ := claims["role"].(string)

			if active, err := isActive(r.Context(), userID); err != nil {
				http.Error(w, `{"error":"unable to verify account"}`, http.StatusServiceUnavailable)
				return
			} else if !active {
				http.Error(w, `{"error":"account is not active"}`, http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), contextKeyUserID, userID)
			ctx = context.WithValue(ctx, contextKeyRole, role)

			next.ServeHTTP(w, r.WithContext(ctx))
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
				token, err := jwt.Parse(parts[1], func(t *jwt.Token) (interface{}, error) {
					if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
						return nil, jwt.ErrSignatureInvalid
					}
					return []byte(jwtSecret), nil
				})
				if err == nil && token.Valid {
					if claims, ok := token.Claims.(jwt.MapClaims); ok {
						userID, _ := claims["sub"].(string)
						role, _ := claims["role"].(string)
						if active, err := isActive(r.Context(), userID); err == nil && active && userID != "" {
							ctx := context.WithValue(r.Context(), contextKeyUserID, userID)
							r = r.WithContext(context.WithValue(ctx, contextKeyRole, role))
						}
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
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
