package middleware

import (
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/agriconnect/backend/internal/metrics"
)

// RequestLog writes one line per request: id, method, the ROUTE PATTERN (/api/users/{id}, never the real address),
// status, size and time. The real path and the query string are left out on purpose: they carry ids, search words and
// one-time tokens (reset and invitation links). It keeps http.Flusher (the AI chat streams), because the response is
// wrapped with chi's wrapper, which passes Flush through.
func RequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		done := metrics.Default.InFlight()
		defer done()
		ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		route := "unmatched"
		if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
			route = rc.RoutePattern()
		}
		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		metrics.Default.Observe(r.Method, route, status, time.Since(start))
		// #nosec G706 -- the id is a validated token, the method a Go-validated token, the route a pattern from our own router
		log.Printf("req %s %s %s %d %dB %s", chimiddleware.GetReqID(r.Context()), r.Method, route, status, ww.BytesWritten(), time.Since(start).Round(time.Millisecond))
	})
}
