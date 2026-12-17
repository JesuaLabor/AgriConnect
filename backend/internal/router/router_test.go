package router

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/handler"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
)

const secret = "test-secret-test-secret-test-secret"

func token(t *testing.T, role string) string {
	t.Helper()
	now := time.Now()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": "agriconnect-api", "aud": "agriconnect", "sub": "507f1f77bcf86cd799439011", "role": role, "sid": "507f1f77bcf86cd799439012", "tv": 0,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix()}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The audit route must reject anonymous and non-privileged callers and expose no write method.
// Handlers are nil except the audit one: only auth/RBAC (which run before the handler) are exercised.
func TestAuditRouteAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, handler.NewAuditHandler(nil), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")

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
	for _, role := range []string{"lgu_staff", "tenant_admin", "super_admin"} {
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
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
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

// Platform routes are for the Platform Admin only; /api/tenant is for a tenant's own team only. Handlers are
// nil: only auth and role checks, which run before the handler, are exercised.
func TestTenantRoutesAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(method, path, authz string) int {
		req := httptest.NewRequest(method, path, nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	platform := [][2]string{
		{"GET", "/api/platform/tenants"}, {"POST", "/api/platform/tenants"},
		{"PUT", "/api/platform/tenants/507f1f77bcf86cd799439011/status"},
		{"POST", "/api/platform/tenants/507f1f77bcf86cd799439011/admin"},
	}
	team := [][2]string{
		{"GET", "/api/tenant/me"}, {"GET", "/api/tenant/staff"}, {"POST", "/api/tenant/staff"},
		{"POST", "/api/tenant/invites"}, {"POST", "/api/tenant/invites/bulk"}, {"POST", "/api/tenant/invites/bulk-jobs"}, {"GET", "/api/tenant/invites/bulk-jobs/x"},
	}
	for _, e := range append(append([][2]string{}, platform...), team...) {
		if got := do(e[0], e[1], ""); got != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d, want 401", e[0], e[1], got)
		}
	}
	for _, e := range platform {
		for _, role := range []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"} {
			if got := do(e[0], e[1], token(t, role)); got != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", role, e[0], e[1], got)
			}
		}
	}
	for _, e := range team {
		for _, role := range []string{"farmer", "buyer", "supplier", "super_admin"} {
			if got := do(e[0], e[1], token(t, role)); got != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", role, e[0], e[1], got)
			}
		}
	}
}

// Crop catalog and price governance: only the Platform Admin writes the catalog or decides requests, only a
// municipality's team edits prices (the Platform Admin may only delete). Handlers are nil: only auth and role
// checks, which run before the handler, are exercised.
func TestCropAndPriceRoutesAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(method, path, authz string) int {
		req := httptest.NewRequest(method, path, nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	const id = "507f1f77bcf86cd799439011"
	type route struct{ method, path string }
	tests := []struct {
		name   string
		routes []route
		denied []string
	}{
		{"catalog writes", []route{
			{"GET", "/api/platform/crops"}, {"POST", "/api/platform/crops"}, {"PUT", "/api/platform/crops/" + id},
			{"PUT", "/api/platform/crops/" + id + "/retire"}, {"PUT", "/api/platform/crops/" + id + "/reactivate"},
			{"GET", "/api/platform/crops/unmatched"}, {"POST", "/api/platform/crops/unmatched/assign"},
		}, []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		{"request decisions", []route{
			{"GET", "/api/crop-requests/pending-count"}, {"PUT", "/api/crop-requests/" + id + "/approve"}, {"PUT", "/api/crop-requests/" + id + "/reject"},
		}, []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		{"asking for a crop", []route{{"GET", "/api/crop-requests"}, {"POST", "/api/crop-requests"}}, []string{"farmer", "buyer", "supplier"}},
		{"recording and editing prices", []route{{"POST", "/api/market-prices"}, {"PUT", "/api/market-prices/" + id}}, []string{"farmer", "buyer", "supplier", "super_admin"}},
		{"deleting prices", []route{{"DELETE", "/api/market-prices/" + id}}, []string{"farmer", "buyer", "supplier"}},
		{"price alerts", []route{{"GET", "/api/price-watches"}, {"POST", "/api/price-watches"}, {"PUT", "/api/price-watches/" + id}, {"DELETE", "/api/price-watches/" + id}}, []string{"lgu_staff", "tenant_admin", "super_admin"}},
		{"platform overview", []route{{"GET", "/api/platform/overview"}}, []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		{"unmatched places", []route{{"GET", "/api/platform/places/unmatched"}, {"POST", "/api/platform/places/assign"}}, []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		{"audit export", []route{{"GET", "/api/audit-logs/export"}}, []string{"farmer", "buyer", "supplier"}},
		{"bulk price entry", []route{{"POST", "/api/market-prices/bulk"}}, []string{"farmer", "buyer", "supplier", "super_admin"}},
		{"plans, subscriptions and invoices", []route{
			{"GET", "/api/platform/billing/settings"}, {"GET", "/api/platform/plans"}, {"POST", "/api/platform/plans"}, {"PUT", "/api/platform/plans/gold"},
			{"GET", "/api/platform/tenants/" + id + "/quote"}, {"PUT", "/api/platform/tenants/" + id + "/subscription"},
			{"POST", "/api/platform/tenants/" + id + "/convert-pilot"}, {"POST", "/api/platform/tenants/" + id + "/invoices"},
			{"GET", "/api/platform/tenants/" + id + "/export"},
			{"GET", "/api/platform/invoices"}, {"GET", "/api/platform/invoices/" + id}, {"POST", "/api/platform/invoices/" + id + "/issue"},
			{"POST", "/api/platform/invoices/" + id + "/pay"}, {"POST", "/api/platform/invoices/" + id + "/void"},
		}, []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		{"a tenant admin's billing (staff never see it)", []route{{"GET", "/api/billing"}, {"GET", "/api/billing/invoices/" + id}}, []string{"farmer", "buyer", "supplier", "lgu_staff", "super_admin"}},
		{"tenant data export", []route{{"GET", "/api/tenant/export"}}, []string{"farmer", "buyer", "supplier", "super_admin"}},
	}
	for _, tc := range tests {
		for _, rt := range tc.routes {
			if got := do(rt.method, rt.path, ""); got != http.StatusUnauthorized {
				t.Errorf("%s: anonymous %s %s: %d, want 401", tc.name, rt.method, rt.path, got)
			}
			for _, role := range tc.denied {
				if got := do(rt.method, rt.path, token(t, role)); got != http.StatusForbidden {
					t.Errorf("%s: %s %s %s: %d, want 403", tc.name, role, rt.method, rt.path, got)
				}
			}
		}
	}
	if got := do("GET", "/api/market-prices/reference", ""); got == http.StatusUnauthorized || got == http.StatusForbidden {
		t.Errorf("public usual-price read: %d", got)
	}
	for _, path := range []string{"/api/locations", "/api/locations/version", "/api/locations/search?q=cebu", "/api/locations/1000000000"} {
		if got := do("GET", path, ""); got == http.StatusUnauthorized || got == http.StatusForbidden {
			t.Errorf("public location read %s: %d", path, got)
		}
	}
	// The catalog is public to read.
	if got := do("GET", "/api/crops", ""); got == http.StatusUnauthorized || got == http.StatusForbidden {
		t.Errorf("public catalog read: %d", got)
	}
}

// The jobs route is for the scheduler only: it does not exist without JOBS_SECRET and needs a signed request otherwise (the signature
// checks themselves are tested in the handler package).
func TestJobsRouteNeedsTheSecret(t *testing.T) {
	call := func(secretSet, header string) int {
		r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, handler.NewJobsHandler(nil, secretSet), nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
		req := httptest.NewRequest("POST", "/api/internal/jobs/run", nil)
		if header != "" {
			req.Header.Set("X-Jobs-Secret", header)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := call("", "anything"); got != http.StatusNotFound {
		t.Errorf("secret unset: %d, want 404", got)
	}
	for _, h := range []string{"", "wrong", "s3cret ", "S3CRET"} {
		if got := call("s3cret", h); got != http.StatusUnauthorized {
			t.Errorf("header %q: %d, want 401", h, got)
		}
	}
	for _, role := range []string{"super_admin", "tenant_admin"} { // a user token is not the scheduler's secret
		r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, handler.NewJobsHandler(nil, "s3cret"), nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
		req := httptest.NewRequest("POST", "/api/internal/jobs/run", nil)
		req.Header.Set("Authorization", "Bearer "+token(t, role))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s token: %d, want 401", role, rec.Code)
		}
	}
}

// The chat streams server-sent events, so no global middleware may hide http.Flusher: the first event must reach the client
// while the handler is still working.
func TestGlobalMiddlewareKeepsStreamingWorking(t *testing.T) {
	r := chi.NewRouter()
	r.Use(globalMiddleware("")...)
	release := make(chan struct{})
	r.Get("/stream", func(w http.ResponseWriter, req *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Error("a middleware hides http.Flusher")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("event: delta\ndata: {}\n\n"))
		fl.Flush()
		<-release
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	res, err := http.Get(srv.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	line, err := bufio.NewReader(res.Body).ReadString('\n') // arrives while the handler is still blocked
	close(release)
	if err != nil || !strings.HasPrefix(line, "event: delta") {
		t.Errorf("first event not streamed: %q %v", line, err)
	}
}

// The AI routes: the admin's connection is the Municipal/City Admin's alone, the assistant is for the admin and staff, and
// the Platform Admin's switch is the Platform Admin's alone. Handlers are nil: only auth and role checks run.
func TestAIRoutesAccessControl(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(method, path, authz string) int {
		req := httptest.NewRequest(method, path, nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	const id = "507f1f77bcf86cd799439011"
	type route struct{ method, path string }
	for name, tc := range map[string]struct {
		routes []route
		denied []string
	}{
		"connection": {[]route{{"GET", "/api/tenant/ai/settings"}, {"PUT", "/api/tenant/ai/settings"}, {"DELETE", "/api/tenant/ai/settings"}, {"POST", "/api/tenant/ai/test"}, {"GET", "/api/tenant/ai/usage"}},
			[]string{"farmer", "buyer", "supplier", "lgu_staff", "super_admin"}},
		// everyone with an account is let in by the router (the service checks who may use it: the admin, allowed staff, members of a
		// role the admin switched on, and the Platform Admin with their own connection), so only anonymous callers are refused here
		"assistant": {[]route{{"GET", "/api/ai/status"}, {"POST", "/api/ai/chat"}, {"POST", "/api/ai/consent"}, {"DELETE", "/api/ai/consent"}, {"GET", "/api/ai/conversations"}, {"GET", "/api/ai/conversations/" + id}, {"DELETE", "/api/ai/conversations/" + id}},
			nil},
		// the Platform Admin's own AgriBot connection
		"platform connection": {[]route{{"GET", "/api/platform/ai/settings"}, {"PUT", "/api/platform/ai/settings"}, {"DELETE", "/api/platform/ai/settings"}, {"POST", "/api/platform/ai/test"}, {"GET", "/api/platform/ai/usage"}},
			[]string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
		"platform switch": {[]route{{"GET", "/api/platform/tenants/" + id + "/ai"}, {"PUT", "/api/platform/tenants/" + id + "/ai"}},
			[]string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"}},
	} {
		for _, rt := range tc.routes {
			if got := do(rt.method, rt.path, ""); got != http.StatusUnauthorized {
				t.Errorf("%s: anonymous %s %s: %d, want 401", name, rt.method, rt.path, got)
			}
			for _, role := range tc.denied {
				if got := do(rt.method, rt.path, token(t, role)); got != http.StatusForbidden {
					t.Errorf("%s: %s %s %s: %d, want 403", name, role, rt.method, rt.path, got)
				}
			}
		}
	}
}

// Shopping is for farmers and buyers only: the Platform Admin, the municipality's team and suppliers are refused
// before any handler runs.
func TestOnlyFarmersAndBuyersMayPlaceOrders(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	for _, path := range []string{"/api/produce/transactions", "/api/supply/orders"} {
		for _, role := range []string{"super_admin", "tenant_admin", "lgu_staff", "supplier"} {
			req := httptest.NewRequest("POST", path, nil)
			req.Header.Set("Authorization", "Bearer "+token(t, role))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d, want 403", role, path, rec.Code)
			}
		}
	}
}

// Profiles are for signed-in accounts only.
func TestProfileRoutesNeedSignIn(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	for _, rt := range [][2]string{{"GET", "/api/community/profiles/me"}, {"GET", "/api/community/profiles/507f1f77bcf86cd799439011"}, {"GET", "/api/community/profiles/507f1f77bcf86cd799439011/posts"}, {"PUT", "/api/community/profiles/me"},
		{"GET", "/api/community/profiles/507f1f77bcf86cd799439011/offers"}, {"POST", "/api/community/profiles/507f1f77bcf86cd799439011/follow"}, {"DELETE", "/api/community/profiles/507f1f77bcf86cd799439011/follow"},
		{"GET", "/api/community/blocks"}, {"POST", "/api/community/blocks/507f1f77bcf86cd799439011"}, {"DELETE", "/api/community/blocks/507f1f77bcf86cd799439011"},
		{"GET", "/api/community/people"}, {"POST", "/api/community/reports"}, {"GET", "/api/platform/reports"}, {"PUT", "/api/platform/reports/507f1f77bcf86cd799439011/resolve"},
		{"GET", "/api/produce/transactions/507f1f77bcf86cd799439011"}, {"GET", "/api/supply/orders/507f1f77bcf86cd799439011"}} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(rt[0], rt[1], nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d, want 401", rt[0], rt[1], rec.Code)
		}
	}
}

// Member reports are read and resolved by the Platform Admin only.
func TestReportsRoutesArePlatformAdminOnly(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	for _, rt := range [][2]string{{"GET", "/api/platform/reports"}, {"PUT", "/api/platform/reports/507f1f77bcf86cd799439011/resolve"}} {
		for _, role := range []string{"farmer", "buyer", "supplier", "lgu_staff", "tenant_admin"} {
			req := httptest.NewRequest(rt[0], rt[1], nil)
			req.Header.Set("Authorization", "Bearer "+token(t, role))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", role, rt[0], rt[1], rec.Code)
			}
		}
	}
}

// The uploads folder is served as files only: no directory listing (which would name every upload), and no method but GET and HEAD.
func TestUploadsAreServedWithoutListing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "0123abcd.png"), []byte("png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, dir, "")
	get := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}
	if rec := get("GET", "/uploads/0123abcd.png"); rec.Code != 200 || rec.Body.String() != "png-bytes" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("file: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	for _, p := range []string{"/uploads/", "/uploads", "/uploads/sub/", "/uploads/sub"} {
		if rec := get("GET", p); rec.Code == 200 || strings.Contains(rec.Body.String(), "0123abcd") {
			t.Errorf("%s listed the folder: %d %q", p, rec.Code, rec.Body.String())
		}
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		if rec := get(m, "/uploads/0123abcd.png"); rec.Code == 200 {
			t.Errorf("%s was served", m)
		}
	}
}

// The API server has a write timeout. A handler that extends its own deadline through http.ResponseController (the AI chat) must still be
// able to, through every global middleware; one that does not is cut off.
func TestWriteTimeoutCanBeExtendedThroughTheMiddleware(t *testing.T) {
	r := chi.NewRouter()
	r.Use(globalMiddleware("")...)
	r.Get("/long", func(w http.ResponseWriter, req *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Errorf("a middleware hides the response controller: %v", err)
		}
		time.Sleep(700 * time.Millisecond)
		w.Write([]byte("done"))
	})
	r.Get("/slow", func(w http.ResponseWriter, req *http.Request) {
		time.Sleep(700 * time.Millisecond)
		w.Write([]byte("done"))
	})
	srv := httptest.NewUnstartedServer(r)
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	defer srv.Close()
	if res, err := http.Get(srv.URL + "/long"); err != nil {
		t.Errorf("the extended request failed: %v", err)
	} else {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != "done" {
			t.Errorf("extended body %q", b)
		}
	}
	if res, err := http.Get(srv.URL + "/slow"); err == nil {
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) == "done" {
			t.Error("the write timeout did not apply to a handler that did not extend it")
		}
	}
}

func TestHealthzAnswersOnlyOk(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Errorf("healthz: %d %q", rec.Code, rec.Body.String())
	}
}

// JSON answers are compressed for clients that accept it; event streams and clients that do not ask are left alone.
func TestJSONIsCompressedOnRequest(t *testing.T) {
	r := chi.NewRouter()
	r.Use(globalMiddleware("")...)
	body := strings.Repeat(`{"crop":"Tomato","price":42.5},`, 200)
	r.Get("/json", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("[" + body + "{}]"))
	})
	r.Get("/events", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("event: x\ndata: {}\n\n"))
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}} // see the raw answer

	do := func(path, encoding string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if encoding != "" {
			req.Header.Set("Accept-Encoding", encoding)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := do("/json", "gzip")
	defer res.Body.Close()
	zr, err := gzip.NewReader(res.Body)
	if res.Header.Get("Content-Encoding") != "gzip" || err != nil {
		t.Fatalf("not compressed: %q %v", res.Header.Get("Content-Encoding"), err)
	}
	if out, _ := io.ReadAll(zr); !strings.HasPrefix(string(out), `[{"crop":"Tomato"`) {
		t.Error("the compressed answer is not the JSON")
	}
	if res.Header.Get("Vary") == "" {
		t.Error("a compressed answer must vary by Accept-Encoding")
	}
	plain := do("/json", "")
	defer plain.Body.Close()
	if plain.Header.Get("Content-Encoding") != "" {
		t.Error("compressed for a client that did not ask")
	}
	ev := do("/events", "gzip")
	defer ev.Body.Close()
	if ev.Header.Get("Content-Encoding") != "" {
		t.Error("an event stream was compressed")
	}
}

func TestReadyzFollowsTheReadyCheck(t *testing.T) {
	defer func() { ReadyCheck = nil }()
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	code := func() int {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
		return rec.Code
	}
	if code() != http.StatusOK {
		t.Error("a copy with no check must be ready")
	}
	ReadyCheck = func(context.Context) error { return nil }
	if code() != http.StatusOK {
		t.Error("a passing check must be ready")
	}
	ReadyCheck = func(context.Context) error { return errors.New("db down") }
	if code() != http.StatusServiceUnavailable {
		t.Error("a failing check must answer 503")
	}
}

// Renewing a session has its own limit: the sign-in routes stay at AuthRatePerMinute, and a busy address that has used that up can still renew
// (every signed-in device does, and phones share mobile-data addresses), until its own, wider limit.
func TestRefreshHasItsOwnRateLimit(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	post := func(path string) (code int) {
		defer func() {
			if recover() != nil {
				code = http.StatusInternalServerError // reached the (empty) handler: the limiter let it through
			}
		}()
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.RemoteAddr = "203.0.113.9:4000"
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 1; i <= AuthRatePerMinute; i++ {
		if got := post("/api/auth/login"); got == http.StatusTooManyRequests {
			t.Fatalf("login %d was limited too early", i)
		}
	}
	if got := post("/api/auth/login"); got != http.StatusTooManyRequests {
		t.Errorf("login past its limit: %d, want 429", got)
	}
	for i := 1; i <= AuthRefreshPerMinute; i++ {
		if got := post("/api/auth/refresh"); got == http.StatusTooManyRequests {
			t.Fatalf("refresh %d was limited, but the sign-in count must not be shared with it", i)
		}
	}
	if got := post("/api/auth/refresh"); got != http.StatusTooManyRequests {
		t.Errorf("refresh past its own limit: %d, want 429", got)
	}
}

// The rotation planner is for farmers only. Handlers are nil: only auth and role checks, which run before the handler, are exercised.
func TestRotationRoutesAreFarmerOnly(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(method, path, authz string) int {
		req := httptest.NewRequest(method, path, nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, e := range [][2]string{{"GET", "/api/rotation-planner/crops"}, {"POST", "/api/rotation-planner/suggest"}, {"POST", "/api/rotation-planner/apply"}} {
		if got := do(e[0], e[1], ""); got != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: %d, want 401", e[0], e[1], got)
		}
		for _, role := range []string{"buyer", "supplier", "lgu_staff", "tenant_admin", "super_admin"} {
			if got := do(e[0], e[1], token(t, role)); got != http.StatusForbidden {
				t.Errorf("%s %s %s: %d, want 403", role, e[0], e[1], got)
			}
		}
	}
}

// The field report is for farmers only; the outline is read by the handler, which these checks never reach.
func TestFieldReportRouteIsFarmerOnly(t *testing.T) {
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	do := func(authz string) int {
		req := httptest.NewRequest("POST", "/api/field-report/analyze", nil)
		if authz != "" {
			req.Header.Set("Authorization", "Bearer "+authz)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := do(""); got != http.StatusUnauthorized {
		t.Errorf("anonymous: %d, want 401", got)
	}
	for _, role := range []string{"buyer", "supplier", "lgu_staff", "tenant_admin", "super_admin"} {
		if got := do(token(t, role)); got != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", role, got)
		}
	}
}
