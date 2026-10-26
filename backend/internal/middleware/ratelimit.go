package middleware

import (
	"net/http"
	"sync"
	"time"
)

// RateLimit allows at most n requests per window for each client IP (fixed window).
// shortcut: in-memory and per-process, and the IP comes from RealIP (spoofable without a trusted proxy); use a shared store if the API scales out.
func RateLimit(n int, window time.Duration) func(http.Handler) http.Handler {
	type bucket struct {
		count int
		reset time.Time
	}
	var (
		mu      sync.Mutex
		buckets = map[string]*bucket{}
	)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := r.RemoteAddr
			if i := lastColon(ip); i > 0 {
				ip = ip[:i]
			}
			now := time.Now()

			mu.Lock()
			if len(buckets) > 10000 { // bound memory under address-rotating floods
				for k, b := range buckets {
					if now.After(b.reset) {
						delete(buckets, k)
					}
				}
			}
			b := buckets[ip]
			if b == nil || now.After(b.reset) {
				b = &bucket{reset: now.Add(window)}
				buckets[ip] = b
			}
			b.count++
			limited := b.count > n
			mu.Unlock()

			if limited {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"error":"too many requests, please try again later"}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func lastColon(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ':' {
			return i
		}
	}
	return -1
}

// SecurityHeaders sets baseline hardening headers on every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
