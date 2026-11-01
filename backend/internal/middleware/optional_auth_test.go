package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestOptionalJWTAuth(t *testing.T) {
	const secret = "optional-secret-optional-secret-1234"
	sign := func(key string, exp time.Duration) string {
		now := time.Now()
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": TokenIssuer, "aud": TokenAudience, "sub": "u1", "role": "farmer", "sid": "s1", "tv": 0,
			"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(exp).Unix()}).SignedString([]byte(key))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	seen := ""
	h := OptionalJWTAuth(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = GetUserID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	for name, tc := range map[string]struct{ header, want string }{
		"no header":    {"", ""},
		"valid token":  {"Bearer " + sign(secret, time.Hour), "u1"},
		"wrong key":    {"Bearer " + sign("another-secret-another-secret-1234", time.Hour), ""},
		"expired":      {"Bearer " + sign(secret, -time.Hour), ""},
		"garbage":      {"Bearer not-a-token", ""},
		"wrong scheme": {"Basic abc", ""},
	} {
		seen = "unset"
		req := httptest.NewRequest("GET", "/", nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || seen != tc.want {
			t.Errorf("%s: status %d, user %q, want 200 and %q", name, rec.Code, seen, tc.want)
		}
	}
}
