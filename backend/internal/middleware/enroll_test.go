package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/authtoken"
	"github.com/golang-jwt/jwt/v5"
)

const mfaSecret = "test-secret-test-secret-test-secret"

func accessToken(t *testing.T) string {
	t.Helper()
	now := time.Now()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": TokenIssuer, "aud": TokenAudience, "sub": "507f1f77bcf86cd799439011", "role": "farmer", "sid": "s1", "tv": 0,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix()}).SignedString([]byte(mfaSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func run(h http.Handler, token string) (code int, user string, enroll bool) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Header().Get("X-User"), rec.Header().Get("X-Enroll") == "true"
}

var echo = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-User", GetUserID(r.Context()))
	if IsEnrollment(r.Context()) {
		w.Header().Set("X-Enroll", "true")
	}
})

// A challenge or enrollment token must never open an ordinary route, whatever its claims say.
func TestTwoStepTokensDoNotOpenOrdinaryRoutes(t *testing.T) {
	challenge, _ := authtoken.Issue(mfaSecret, "507f1f77bcf86cd799439011", authtoken.Challenge, time.Minute)
	enroll, _ := authtoken.Issue(mfaSecret, "507f1f77bcf86cd799439011", authtoken.Enroll, time.Minute)

	strict := JWTAuth(mfaSecret)(echo)
	optional := OptionalJWTAuth(mfaSecret)(echo)
	for name, tok := range map[string]string{"challenge": challenge, "enrollment": enroll} {
		if code, _, _ := run(strict, tok); code != http.StatusUnauthorized {
			t.Errorf("%s token on a protected route: %d", name, code)
		}
		if code, user, _ := run(optional, tok); code != http.StatusOK || user != "" {
			t.Errorf("%s token on an optional-auth route identified the caller as %q", name, user)
		}
	}
	// and an ordinary access token is not an enrollment or challenge token
	if _, err := authtoken.Parse(mfaSecret, accessToken(t), authtoken.Enroll); err == nil {
		t.Error("an access token passed as an enrollment token")
	}
}

func TestEnrollOrJWT(t *testing.T) {
	h := EnrollOrJWT(mfaSecret)(echo)
	enroll, _ := authtoken.Issue(mfaSecret, "507f1f77bcf86cd799439011", authtoken.Enroll, time.Minute)
	challenge, _ := authtoken.Issue(mfaSecret, "507f1f77bcf86cd799439011", authtoken.Challenge, time.Minute)
	expired, _ := authtoken.Issue(mfaSecret, "507f1f77bcf86cd799439011", authtoken.Enroll, -time.Minute)
	other, _ := authtoken.Issue("another-secret-another-secret-12345", "507f1f77bcf86cd799439011", authtoken.Enroll, time.Minute)

	if code, user, isEnroll := run(h, enroll); code != 200 || user != "507f1f77bcf86cd799439011" || !isEnroll {
		t.Errorf("enrollment token: %d %q %v", code, user, isEnroll)
	}
	if code, _, isEnroll := run(h, accessToken(t)); code != 200 || isEnroll {
		t.Errorf("access token: %d enroll=%v", code, isEnroll)
	}
	for name, tok := range map[string]string{"none": "", "challenge": challenge, "expired": expired, "other secret": other, "garbage": "x.y.z"} {
		if code, _, _ := run(h, tok); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, code)
		}
	}
}
