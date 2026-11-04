package middleware

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CounterStore counts hits per key in fixed windows (repository.LoginAttemptRepository: one atomic upsert in MongoDB, shared by every
// API instance, expired by a TTL index).
type CounterStore interface {
	Fail(ctx context.Context, key string, window time.Duration, now time.Time) (int, error)
}

var (
	rateStore  CounterStore
	limiterSeq atomic.Int64
)

// SetRateLimitStore makes RateLimit count in a shared store, so a limit holds across API instances. Without one, limits are per process.
func SetRateLimitStore(s CounterStore) { rateStore = s }

func tooMany(w http.ResponseWriter, retry time.Duration) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"too many requests, please try again later"}`))
}

// RateLimit allows at most n requests per window for each client address (fixed window). Each limiter is named by the order the routes
// are built in (the same in every instance), and counts in the shared store when one is set; if the store fails, the process's own
// count is used instead, so a database problem never switches limits off.
func RateLimit(n int, window time.Duration) func(http.Handler) http.Handler {
	name := fmt.Sprintf("rl%d", limiterSeq.Add(1))
	local := RateLimitLocal(n, window)
	return func(next http.Handler) http.Handler {
		localNext := local(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rateStore == nil {
				localNext.ServeHTTP(w, r)
				return
			}
			now := time.Now()
			count, err := rateStore.Fail(r.Context(), "rl:"+name+":"+hostOf(r.RemoteAddr), window, now)
			if err != nil {
				log.Printf("⚠️  rate limit store: %v", err)
				localNext.ServeHTTP(w, r)
				return
			}
			if count > n {
				tooMany(w, window-now.Sub(now.Truncate(window)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitLocal is RateLimit counted in this process only: for busy public reads where a database write per request would cost more
// than an approximate limit is worth.
func RateLimitLocal(n int, window time.Duration) func(http.Handler) http.Handler {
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
			ip := hostOf(r.RemoteAddr)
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
			limited, retry := b.count > n, time.Until(b.reset)
			mu.Unlock()

			if limited {
				tooMany(w, retry)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets baseline hardening headers on every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		// Browsers ignore HSTS over plain http, so it is always sent; the API serves no camera, microphone, location or payment feature.
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		// The API answers JSON, pictures and videos, never a page: if one is ever opened as a page, nothing may load or run in it, and
		// it may not be framed.
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") { // answers about people are not kept by browsers or proxies (a handler can still set its own value)
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
