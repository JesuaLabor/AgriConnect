package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// bufferedResponse holds an answer until PublicCache has decided how to send it.
type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}

// PublicCache is for GET routes whose answer is the same for every caller (signed in or not): the crop catalog, programs, market prices,
// crop listings and supply products. A successful answer gets a weak ETag (a hash of the body) and `Cache-Control: public, max-age=0,
// s-maxage=<shared>, must-revalidate`: a browser always asks again but is told "304 Not Modified" with no body when nothing changed, and a
// shared cache in front of the API (the CDN of SCALING_PLAN.md phase 6) may serve it for a few seconds. max-age stays 0 so a person who just
// posted a listing sees it on the next load. Never put this on a route that reads who is calling: those keep the default `no-store`.
// Errors are never cached. The body is held in memory, so use it only on bounded answers (lists are capped, see repository.Page).
func PublicCache(shared time.Duration) func(http.Handler) http.Handler {
	cc := fmt.Sprintf("public, max-age=0, s-maxage=%d, must-revalidate", int(shared.Seconds()))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			buf := &bufferedResponse{header: w.Header()}
			next.ServeHTTP(buf, r)
			status := buf.status
			if status == 0 {
				status = http.StatusOK
			}
			h := w.Header()
			if status == http.StatusOK {
				sum := sha256.Sum256(buf.body.Bytes())
				etag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
				h.Set("ETag", etag)
				h.Set("Cache-Control", cc)
				h.Add("Vary", "Origin") // the CORS answer depends on the caller's origin
				if etagMatches(r.Header.Get("If-None-Match"), etag) {
					h.Del("Content-Type")
					h.Del("Content-Length")
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
			w.WriteHeader(status)
			_, _ = w.Write(buf.body.Bytes())
		})
	}
}

// etagMatches reports whether an If-None-Match header lists etag (weak comparison, as for GET) or is "*".
func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	if strings.TrimSpace(header) == "*" {
		return true
	}
	want := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(part), "W/") == want {
			return true
		}
	}
	return false
}
