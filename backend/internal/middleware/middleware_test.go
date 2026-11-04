package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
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
	SetAuthChecks(func(context.Context, string) (UserInfo, error) { return UserInfo{Active: active}, nil }, nil)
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

func TestRequestIDIsEchoedAndNeverTakenFromAHostileHeader(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = chimiddleware.GetReqID(r.Context()) }))
	run := func(sent string) string {
		req := httptest.NewRequest("GET", "/", nil)
		if sent != "" {
			req.Header.Set("X-Request-ID", sent)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("X-Request-ID") != seen || seen == "" {
			t.Fatalf("header %q, context %q", rec.Header().Get("X-Request-ID"), seen)
		}
		return seen
	}
	if got := run("client-id-12345"); got != "client-id-12345" {
		t.Errorf("a plain id was not kept: %q", got)
	}
	for _, bad := range []string{"x", "has space in it", "line\r\nbreak: x", "<script>alert(1)</script>", strings.Repeat("a", 200), "id; DROP"} {
		if got := run(bad); got == bad || len(got) != 24 {
			t.Errorf("%q was used as the request id (%q)", bad, got)
		}
	}
	if a, b := run(""), run(""); a == b {
		t.Error("two requests got the same id")
	}
}

func TestSecurityAndExposedHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	SecurityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	for _, h := range []string{"Strict-Transport-Security", "Permissions-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy", "Content-Security-Policy"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("%s is missing", h)
		}
	}
	if c := rec.Header().Get("Content-Security-Policy"); !strings.Contains(c, "default-src 'none'") || !strings.Contains(c, "frame-ancestors 'none'") {
		t.Errorf("CSP %q", c)
	}
	for path, want := range map[string]string{"/api/users/me": "no-store", "/uploads/x.png": ""} {
		r := httptest.NewRecorder()
		SecurityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		if got := r.Header().Get("Cache-Control"); got != want {
			t.Errorf("Cache-Control on %s = %q, want %q", path, got, want)
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "https://app.example")
	rec = httptest.NewRecorder()
	CORS("https://app.example")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
	if h := rec.Header().Get("Access-Control-Expose-Headers"); !strings.Contains(h, "WWW-Authenticate") || !strings.Contains(h, "X-Request-ID") {
		t.Errorf("exposed headers %q: a cross-origin client could not read the refresh marker", h)
	}
}
