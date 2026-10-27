package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/handler"
	"github.com/golang-jwt/jwt/v5"
)

const secret = "test-secret-test-secret-test-secret"

func token(t *testing.T, role string) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "507f1f77bcf86cd799439011", "role": role, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The audit route must reject anonymous and non-privileged callers and expose no write method.
// Handlers are nil except the audit one: only auth/RBAC (which run before the handler) are exercised.
func TestAuditRouteAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, handler.NewAuditHandler(nil), secret, t.TempDir(), "")

	do := func(method, authz string) int {
		req := httptest.NewRequest(method, "/api/audit-logs", nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	if got := do("GET", ""); got != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", got)
	}
	for _, role := range []string{"farmer", "buyer", "supplier"} {
		if got := do("GET", token(t, role)); got != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", role, got)
		}
	}
	for _, role := range []string{"lgu_staff", "super_admin"} {
		for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			if got := do(m, token(t, role)); got != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: %d, want 405 (no write route)", role, m, got)
			}
		}
	}
}

// Beneficiary-list routes: anonymous callers are refused, and only staff/admin may change a list.
// Handlers are nil: only auth and role checks, which run before the handler, are exercised.
func TestProgramListRouteAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(method, authz string) int {
		req := httptest.NewRequest(method, "/api/programs/507f1f77bcf86cd799439011/list", nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, m := range []string{"GET", "PUT", "DELETE"} {
		if got := do(m, ""); got != http.StatusUnauthorized {
			t.Errorf("anonymous %s: %d, want 401", m, got)
		}
	}
	for _, role := range []string{"farmer", "buyer", "supplier"} {
		for _, m := range []string{"PUT", "DELETE"} {
			if got := do(m, token(t, role)); got != http.StatusForbidden {
				t.Errorf("%s %s: %d, want 403", role, m, got)
			}
		}
	}
}
