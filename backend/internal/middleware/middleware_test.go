package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/golang-jwt/jwt/v5"
)

const secret = "test-secret-test-secret-test-secret"

func token(t *testing.T, sub, role string, method jwt.SigningMethod) string {
	t.Helper()
	now := time.Now()
	tok := jwt.NewWithClaims(method, jwt.MapClaims{"iss": TokenIssuer, "aud": TokenAudience, "sub": sub, "role": role, "sid": "s1", "tv": 0,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	var key any = []byte(secret)
	if method == jwt.SigningMethodNone {
		key = jwt.UnsafeAllowNoneSignatureType
	}
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func do(h http.Handler, authz string) int {
	req := httptest.NewRequest("GET", "/", nil)
	if authz != "" {
		req.Header.Set("Authorization", authz)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestJWTAuth(t *testing.T) {
	SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetUserID(r.Context()) != "u1" || GetRole(r.Context()) != "farmer" {
			t.Error("claims not injected")
		}
	}))
	cases := map[string]struct {
		authz string
		want  int
	}{
		"missing":   {"", 401},
		"malformed": {"Token abc", 401},
		"garbage":   {"Bearer abc", 401},
		"none alg":  {"Bearer " + token(t, "u1", "farmer", jwt.SigningMethodNone), 401},
		"valid":     {"Bearer " + token(t, "u1", "farmer", jwt.SigningMethodHS256), 200},
	}
	for name, c := range cases {
		if got := do(h, c.authz); got != c.want {
			t.Errorf("%s: got %d want %d", name, got, c.want)
		}
	}
}

func TestJWTAuthRejectsInactiveAccount(t *testing.T) {
	active := true
	SetAuthChecks(func(context.Context, string) (bool, int64, error) { return active, 0, nil }, nil)
	defer SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	auth := "Bearer " + token(t, "inactive-user", "farmer", jwt.SigningMethodHS256)

	if got := do(h, auth); got != 200 {
		t.Fatalf("active user: got %d", got)
	}
	Forget("inactive-user") // skip the 15s TTL
	active = false
	if got := do(h, auth); got != 401 {
		t.Fatalf("suspended user: got %d want 401", got)
	}
}

func TestRequireRole(t *testing.T) {
	SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(RequireRole(models.RoleSuperAdmin)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	if got := do(h, "Bearer "+token(t, "u", "farmer", jwt.SigningMethodHS256)); got != 403 {
		t.Errorf("farmer: got %d want 403", got)
	}
	if got := do(h, "Bearer "+token(t, "u", "super_admin", jwt.SigningMethodHS256)); got != 200 {
		t.Errorf("admin: got %d want 200", got)
	}
}

func TestCORS(t *testing.T) {
	origin := func(allowed, o string) string {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", o)
		rec := httptest.NewRecorder()
		CORS(allowed)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		return rec.Header().Get("Access-Control-Allow-Origin")
	}
	if origin("", "https://evil.example") != "" {
		t.Error("foreign origin allowed by default")
	}
	if origin("", "http://localhost:5173") == "" || origin("", "http://192.168.1.5:5174") == "" {
		t.Error("dev origin rejected")
	}
	if origin("https://app.example", "https://app.example") == "" || origin("https://app.example", "http://localhost:5173") != "" {
		t.Error("allow-list not enforced")
	}
}

func TestRateLimit(t *testing.T) {
	h := RateLimit(3, time.Minute)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	var last int
	for i := 0; i < 4; i++ {
		last = do(h, "")
	}
	if last != 429 {
		t.Errorf("4th request: got %d want 429", last)
	}
}
