package middleware

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// CORS returns a middleware that sets Cross-Origin Resource Sharing headers.
// allowed is a comma-separated origin allow-list. When empty, only dev origins are accepted
// (localhost, loopback and private LAN hosts). Auth is a Bearer header, so credentials are not allowed.
func CORS(allowed string) func(http.Handler) http.Handler {
	ok := OriginAllowed(allowed)
	explicit := strings.TrimSpace(allowed) != ""
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("Vary", "Origin")
			if origin := r.Header.Get("Origin"); origin != "" && ok(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-Requested-With, X-Client-Type, X-Request-ID")
				w.Header().Set("Access-Control-Max-Age", "3600")
				// readable by the app's script across origins: the "refresh me" marker, the wait after a 429, the id to quote in a report
				w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate, Retry-After, X-Request-ID")
				if explicit { // cookies (the refresh token) only for origins named in CORS_ORIGINS, never for the dev fallback
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// OriginAllowed returns the origin check CORS uses: the comma-separated allow-list, or, when it is empty, development origins only.
func OriginAllowed(allowed string) func(origin string) bool {
	allow := map[string]bool{}
	for _, o := range strings.Split(allowed, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allow[o] = true
		}
	}

	return func(origin string) bool {
		if len(allow) > 0 {
			return allow[origin]
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		h := u.Hostname()
		ip := net.ParseIP(h)
		return h == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsPrivate()))
	}
}

// RequireIntent guards the routes that act on the refresh cookie (refresh, sign-out) against cross-site requests: a browser only
// adds the custom header from a script of an allowed origin, and an Origin header, when there is one, must be an allowed origin.
func RequireIntent(allowed string) func(http.Handler) http.Handler {
	ok := OriginAllowed(allowed)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Requested-With") != "XMLHttpRequest" || (r.Header.Get("Origin") != "" && !ok(r.Header.Get("Origin"))) {
				http.Error(w, `{"error":"request not allowed"}`, http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
