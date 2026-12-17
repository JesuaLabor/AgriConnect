package middleware

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// signed makes an access token with the standard claims, changed by mutate.
func signed(t *testing.T, method jwt.SigningMethod, key any, mutate func(jwt.MapClaims)) string {
	t.Helper()
	now := time.Now()
	c := jwt.MapClaims{"iss": TokenIssuer, "aud": TokenAudience, "sub": "u-claims", "role": "farmer", "sid": "s-claims", "tv": 3,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(10 * time.Minute).Unix()}
	if mutate != nil {
		mutate(c)
	}
	s, err := jwt.NewWithClaims(method, c).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func status(h http.Handler, tok string) (int, string) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Header().Get("WWW-Authenticate")
}

func TestAccessTokenClaimsAreEnforced(t *testing.T) {
	SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	key := []byte(secret)
	drop := func(k string) func(jwt.MapClaims) { return func(c jwt.MapClaims) { delete(c, k) } }
	set := func(k string, v any) func(jwt.MapClaims) { return func(c jwt.MapClaims) { c[k] = v } }

	cases := map[string]string{
		"alg none":                           signed(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, nil),
		"HS512, not HS256":                   signed(t, jwt.SigningMethodHS512, key, nil),
		"signed with other":                  signed(t, jwt.SigningMethodHS256, []byte("another-secret-another-secret-1234"), nil),
		"RS256 header (algorithm confusion)": rawToken(`{"alg":"RS256","typ":"JWT"}`, `{"sub":"u","sid":"s","tv":1}`, "c2lnbmF0dXJl"),
		"expired":                            signed(t, jwt.SigningMethodHS256, key, set("exp", time.Now().Add(-time.Minute).Unix())),
		"no expiry":                          signed(t, jwt.SigningMethodHS256, key, drop("exp")),
		"not yet valid":                      signed(t, jwt.SigningMethodHS256, key, set("nbf", time.Now().Add(time.Hour).Unix())),
		"no nbf":                             signed(t, jwt.SigningMethodHS256, key, drop("nbf")),
		"issued in future":                   signed(t, jwt.SigningMethodHS256, key, set("iat", time.Now().Add(time.Hour).Unix())),
		"wrong issuer":                       signed(t, jwt.SigningMethodHS256, key, set("iss", "someone-else")),
		"no issuer":                          signed(t, jwt.SigningMethodHS256, key, drop("iss")),
		"wrong audience":                     signed(t, jwt.SigningMethodHS256, key, set("aud", "another-app")),
		"no session":                         signed(t, jwt.SigningMethodHS256, key, drop("sid")),
		"no token version":                   signed(t, jwt.SigningMethodHS256, key, drop("tv")),
		"no subject":                         signed(t, jwt.SigningMethodHS256, key, drop("sub")),
	}
	for name, tok := range cases {
		if code, marker := status(h, tok); code != 401 || marker == "" {
			t.Errorf("%s: got %d (marker %q), want 401 with the invalid_token marker", name, code, marker)
		}
	}
	if code, _ := status(h, signed(t, jwt.SigningMethodHS256, key, nil)); code != 200 {
		t.Errorf("a good token: got %d", code)
	}
	// a missing header is a 401 without the marker, so a client does not try to refresh for it
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "" {
		t.Errorf("no header: %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestTokenVersionAndSessionAreChecked(t *testing.T) {
	var version int64 = 3
	sessionOK := true
	SetAuthChecks(
		func(context.Context, string) (UserInfo, error) {
			return UserInfo{Active: true, TokenVersion: version}, nil
		},
		func(context.Context, string) (bool, error) { return sessionOK, nil },
	)
	defer SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tok := signed(t, jwt.SigningMethodHS256, []byte(secret), nil)
	reset := func() { Forget("u-claims"); ForgetSession("s-claims") }

	reset()
	if code, _ := status(h, tok); code != 200 {
		t.Fatalf("current version and live session: %d", code)
	}
	version = 4 // sessions were revoked (password change, suspension ...)
	reset()
	if code, marker := status(h, tok); code != 401 || marker == "" {
		t.Errorf("old token version: %d %q", code, marker)
	}
	version = 3
	sessionOK = false // this one session was signed out
	reset()
	if code, _ := status(h, tok); code != 401 {
		t.Errorf("revoked session: %d", code)
	}
	sessionOK = true
	reset()
	if !StillSignedInFor(t, h, tok) {
		t.Error("a live session reported as ended")
	}
}

// StillSignedInFor runs a request through h and reports StillSignedIn from inside the handler.
func StillSignedInFor(t *testing.T, h http.Handler, tok string) bool {
	t.Helper()
	var ok bool
	inner := JWTAuth(secret)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ok = StillSignedIn(r.Context()) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	inner.ServeHTTP(httptest.NewRecorder(), req)
	return ok
}

func TestCredentialsOnlyForListedOrigins(t *testing.T) {
	get := func(allowed, origin string) http.Header {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		CORS(allowed)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		return rec.Header()
	}
	if get("https://app.example", "https://app.example").Get("Access-Control-Allow-Credentials") != "true" {
		t.Error("a listed origin cannot send the cookie")
	}
	if get("", "http://localhost:5173").Get("Access-Control-Allow-Credentials") != "" {
		t.Error("the development fallback allows credentials")
	}
}

func TestRequireIntent(t *testing.T) {
	h := RequireIntent("https://app.example")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	do := func(headers map[string]string) int {
		req := httptest.NewRequest("POST", "/", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if do(nil) != 403 || do(map[string]string{"Origin": "https://app.example"}) != 403 {
		t.Error("a request without the custom header was accepted")
	}
	if do(map[string]string{"X-Requested-With": "XMLHttpRequest", "Origin": "https://evil.example"}) != 403 {
		t.Error("a foreign origin was accepted")
	}
	if do(map[string]string{"X-Requested-With": "XMLHttpRequest", "Origin": "https://app.example"}) != 200 || do(map[string]string{"X-Requested-With": "XMLHttpRequest"}) != 200 {
		t.Error("a legitimate request was refused")
	}
}

// An account that must choose a new password can only do that (and sign out, and set up two-step sign-in) until it has.
func TestMustChangePasswordLimitsWhatCanBeDone(t *testing.T) {
	must := true
	SetAuthChecks(func(context.Context, string) (UserInfo, error) {
		return UserInfo{Active: true, TokenVersion: 3, MustChangePassword: must}, nil
	}, nil)
	defer SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tok := signed(t, jwt.SigningMethodHS256, []byte(secret), nil)
	call := func(method, path string) int {
		Forget("u-claims")
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/users/me", 200}, {"PUT", "/api/users/me/password", 200}, {"POST", "/api/auth/logout", 200}, {"GET", "/api/auth/sessions", 200},
		{"POST", "/api/auth/mfa/setup", 200}, {"PUT", "/api/users/me", 403}, {"GET", "/api/platform/tenants", 403}, {"POST", "/api/platform/tenants", 403},
		{"GET", "/api/audit-logs", 403}, {"GET", "/api/users/me/other", 403}, {"POST", "/api/users/me/password", 403},
	} {
		if got := call(c.method, c.path); got != c.want {
			t.Errorf("%s %s while a password change is due: %d, want %d", c.method, c.path, got, c.want)
		}
	}
	must = false
	if got := call("GET", "/api/platform/tenants"); got != 200 {
		t.Errorf("after the change: %d", got)
	}
}

func TestUnacceptedPrivacyNoticeLimitsWhatCanBeDone(t *testing.T) {
	need := true
	SetAuthChecks(func(context.Context, string) (UserInfo, error) {
		return UserInfo{Active: true, TokenVersion: 3, PrivacyRequired: need}, nil
	}, nil)
	defer SetAuthChecks(nil, nil)
	h := JWTAuth(secret)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tok := signed(t, jwt.SigningMethodHS256, []byte(secret), nil)
	call := func(method, path string) (int, string) {
		Forget("u-claims")
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/users/me", 200}, {"POST", "/api/privacy/accept", 200}, {"PUT", "/api/users/me/password", 200}, {"POST", "/api/auth/logout", 200}, {"GET", "/api/auth/sessions", 200},
		{"PUT", "/api/users/me", 403}, {"GET", "/api/produce/listings", 403}, {"POST", "/api/chat/conversations", 403}, {"GET", "/api/privacy/accept", 403}, {"GET", "/api/farms", 403}, {"POST", "/api/farms/x/submit", 403},
	} {
		got, body := call(c.method, c.path)
		if got != c.want {
			t.Errorf("%s %s before accepting the notice: %d, want %d", c.method, c.path, got, c.want)
		}
		if got == 403 && !strings.Contains(body, "privacy_consent_required") {
			t.Errorf("%s %s: the refusal does not say why: %s", c.method, c.path, body)
		}
	}
	need = false
	if got, _ := call("GET", "/api/produce/listings"); got != 200 {
		t.Errorf("after accepting: %d", got)
	}
}

// rawToken builds a token whose header is chosen by the test (an algorithm-confusion attempt carries a header the signer would not write).
func rawToken(header, payload, sig string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(header)) + "." + enc([]byte(payload)) + "." + sig
}
