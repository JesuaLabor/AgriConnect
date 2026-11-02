package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu   sync.Mutex
	n    map[string]int
	keys []string
	err  error
}

func (f *fakeStore) Fail(_ context.Context, key string, _ time.Duration, _ time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	if f.n == nil {
		f.n = map[string]int{}
	}
	f.n[key]++
	f.keys = append(f.keys, key)
	return f.n[key], nil
}

func hit(h http.Handler, addr string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = addr + ":1000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRateLimitCountsInTheSharedStore(t *testing.T) {
	store := &fakeStore{}
	SetRateLimitStore(store)
	defer SetRateLimitStore(nil)
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	a, b := RateLimit(3, time.Hour)(ok), RateLimit(3, time.Hour)(ok)

	for i := 0; i < 3; i++ {
		if rec := hit(a, "203.0.113.1"); rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := hit(a, "203.0.113.1")
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("4th request: %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// another address, and another limiter, have their own counts (the keys name both)
	if hit(a, "203.0.113.2").Code != 200 || hit(b, "203.0.113.1").Code != 200 {
		t.Error("counts are shared between addresses or between limiters")
	}
	if store.keys[0] == store.keys[len(store.keys)-1] {
		t.Error("two limiters used the same key")
	}
}

func TestRateLimitFallsBackToItsOwnCountWhenTheStoreFails(t *testing.T) {
	SetRateLimitStore(&fakeStore{err: errors.New("db down")})
	defer SetRateLimitStore(nil)
	h := RateLimit(2, time.Hour)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	codes := []int{hit(h, "198.51.100.9").Code, hit(h, "198.51.100.9").Code, hit(h, "198.51.100.9").Code}
	if codes[0] != 200 || codes[1] != 200 || codes[2] != 429 {
		t.Errorf("with the store down: %v (limits must not switch off)", codes)
	}
}
