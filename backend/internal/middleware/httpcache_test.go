package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func cached(status int, body string) http.Handler {
	return PublicCache(15 * time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store") // the global default; PublicCache replaces it on success
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

func get(h http.Handler, method string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPublicCacheEtagAndRevalidation(t *testing.T) {
	h := cached(200, `[{"a":1}]`)
	first := get(h, "GET", nil)
	etag := first.Header().Get("ETag")
	if first.Code != 200 || first.Body.String() != `[{"a":1}]` || etag == "" || len(etag) < 10 {
		t.Fatalf("first answer: %d %q etag %q", first.Code, first.Body.String(), etag)
	}
	if cc := first.Header().Get("Cache-Control"); cc != "public, max-age=0, s-maxage=15, must-revalidate" {
		t.Errorf("Cache-Control: %q", cc)
	}
	if first.Header().Get("Vary") != "Origin" {
		t.Errorf("Vary: %q", first.Header().Get("Vary"))
	}
	for _, inm := range []string{etag, strings.TrimPrefix(etag, "W/"), `"x", ` + etag, "*"} {
		again := get(h, "GET", map[string]string{"If-None-Match": inm})
		if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("If-None-Match %q: %d with %d bytes", inm, again.Code, again.Body.Len())
		}
	}
	if other := get(h, "GET", map[string]string{"If-None-Match": `W/"stale"`}); other.Code != 200 || other.Body.Len() == 0 {
		t.Errorf("a stale tag must get the full answer: %d", other.Code)
	}
	// another body is another tag
	if get(cached(200, `[]`), "GET", nil).Header().Get("ETag") == etag {
		t.Error("two bodies share an ETag")
	}
}

func TestPublicCacheNeverCachesErrorsOrWrites(t *testing.T) {
	bad := get(cached(500, `{"error":"x"}`), "GET", map[string]string{"If-None-Match": "*"})
	if bad.Code != 500 || bad.Header().Get("ETag") != "" || bad.Header().Get("Cache-Control") != "no-store" || bad.Body.Len() == 0 {
		t.Errorf("an error was treated as cacheable: %d %v", bad.Code, bad.Header())
	}
	post := get(cached(200, `{}`), "POST", nil)
	if post.Header().Get("ETag") != "" || post.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a POST was cached: %v", post.Header())
	}
}
