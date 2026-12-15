package router

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

var update = flag.Bool("update", false, "rewrite testdata/routes.golden")

// Every route is classified by the middleware that guards it. The classification is checked against testdata/routes.golden, so a new
// route (or a weaker guard on an old one) fails this test until the change is reviewed and the golden file updated on purpose.
//
//	public         no authentication; every one must be in publicWhy, with its reason
//	optional       a signed-in caller is recognised but not required (public pages with personalised extras)
//	enroll         an enrollment-only token or a normal session (two-step set-up)
//	secret         a shared secret checked by the handler (the scheduler)
//	authenticated  a verified access token; the service decides what the person may do (tenant scope and permission via authorize)
//	role           a verified access token and a role gate in the router (the service still checks tenant scope and permission)
func classify(chain []string) string {
	has := func(name string) bool {
		for _, c := range chain {
			if c == name {
				return true
			}
		}
		return false
	}
	switch {
	case has("JWTAuth") && has("RequireRole"):
		return "role"
	case has("JWTAuth"):
		return "authenticated"
	case has("EnrollOrJWT"):
		return "enroll"
	case has("OptionalJWTAuth"):
		return "optional"
	}
	return "public"
}

// publicWhy lists the routes that need no sign-in and why. A route missing here that has no guard fails the test.
var publicWhy = map[string]string{
	"GET /api/health":                         "liveness probe",
	"GET /api/privacy":                        "the privacy notice is public",
	"GET /api/files/{id}":                     "a signed, expiring link (privatefile) is the credential; every failure answers 404",
	"GET /healthz":                            "liveness probe: answers only ok",
	"GET /readyz":                             "readiness probe: ok, or 503 while the database is down or the copy is draining",
	"POST /api/auth/register":                 "sign-up",
	"POST /api/auth/login":                    "sign-in",
	"POST /api/auth/forgot-password":          "password reset request",
	"POST /api/auth/reset-password":           "the reset link is the credential",
	"POST /api/auth/accept-invite":            "the invitation link is the credential",
	"POST /api/auth/mfa/verify":               "the challenge token in the body is the credential",
	"POST /api/auth/verify-email":             "the e-mailed confirmation link is the credential",
	"POST /api/auth/cancel-deletion":          "the e-mailed cancellation link is the credential",
	"POST /api/auth/refresh":                  "the refresh cookie is the credential (custom header and origin required)",
	"POST /api/auth/logout":                   "the refresh cookie is the credential (custom header and origin required)",
	"POST /api/internal/jobs/run":             "the scheduler's shared secret is checked by the handler; 404 when unset",
	"GET /api/internal/metrics":               "a bearer token (METRICS_TOKEN) is checked by the handler; 404 when unset; counts and timings per route pattern only",
	"GET /api/produce/listings":               "the marketplace is platform-wide and browsable",
	"GET /api/produce/listings/{id}":          "the marketplace is platform-wide and browsable",
	"GET /api/supply/products":                "the marketplace is platform-wide and browsable",
	"GET /api/supply/products/{id}":           "the marketplace is platform-wide and browsable",
	"GET /api/locations":                      "the official place list is public data",
	"GET /api/locations/version":              "the official place list is public data",
	"GET /api/locations/search":               "the official place list is public data",
	"GET /api/locations/{code}":               "the official place list is public data",
	"GET /api/crops":                          "the crop catalog is public data",
	"GET /api/market-prices":                  "market prices are published to everyone",
	"GET /api/market-prices/latest":           "market prices are published to everyone",
	"GET /api/market-prices/reference":        "market prices are published to everyone",
	"GET /api/programs":                       "open programs are published; a beneficiary list is never public (see the list route)",
	"GET /api/programs/{id}":                  "open programs are published; a beneficiary list is never public (see the list route)",
	"GET /api/community/posts/{id}/reactions": "reaction counts of a public post",
	"HEAD /uploads/*":                         "same as GET",
	"GET /uploads/*":                          "uploaded pictures are public by URL (to be replaced by authorized serving, see SECURITY_AUDIT.md #7)",
}

// chainName names a middleware by the constructor it came from. The closures are found by their symbol name, which the compiler
// builds from the constructor (and from the caller when it inlines it, as in "router.New.JWTAuth.func1").
func chainName(mw func(http.Handler) http.Handler) string {
	n := runtime.FuncForPC(reflect.ValueOf(mw).Pointer()).Name()
	for _, known := range []string{"OptionalJWTAuth", "JWTAuth", "EnrollOrJWT", "RequireRole", "RequireIntent", "RateLimit"} {
		if strings.Contains(n, "."+known+".") || strings.HasSuffix(n, "."+known) {
			return known
		}
	}
	return n[strings.LastIndex(n, "/")+1:]
}

func routeTable(t *testing.T) []string {
	t.Helper()
	r := New(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, secret, t.TempDir(), "")
	var lines []string
	err := chi.Walk(r.(chi.Routes), func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(strings.ReplaceAll(route, "/*/", "/"), "/")
		if strings.HasSuffix(route, "/*") && route != "/uploads/*" {
			route = strings.TrimSuffix(route, "/*")
		}
		chain := make([]string, 0, len(mws))
		for _, m := range mws {
			chain = append(chain, chainName(m))
		}
		class := classify(chain)
		key := method + " " + route
		if _, ok := publicWhy[key]; class == "public" && !ok {
			t.Errorf("%s has no guard and is not in publicWhy: add authentication, or list it there with the reason", key)
		}
		lines = append(lines, fmt.Sprintf("%-6s %-52s %s", method, route, class))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return lines
}

func TestRouteGuardsAreReviewed(t *testing.T) {
	got := strings.Join(routeTable(t), "\n") + "\n"
	const file = "testdata/routes.golden"
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/router -run RouteGuards -update)", err)
	}
	if string(want) != got {
		t.Errorf("the routes or their guards changed. Review the change, then run: go test ./internal/router -run RouteGuards -update\n--- want\n%s--- got\n%s", want, got)
	}
}

// publicWhy must not keep entries for routes that no longer exist or have since been protected.
func TestPublicListIsCurrent(t *testing.T) {
	seen := map[string]bool{}
	for _, l := range routeTable(t) {
		f := strings.Fields(l)
		if f[2] == "public" {
			seen[f[0]+" "+f[1]] = true
		}
	}
	for k := range publicWhy {
		if !seen[k] {
			t.Errorf("publicWhy lists %q, which is not a public route any more", k)
		}
	}
}
