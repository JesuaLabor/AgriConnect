package middleware

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/metrics"
	"github.com/go-chi/chi/v5"
)

func TestRequestLogHidesAddressesAndKeepsFlush(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	r := chi.NewRouter()
	r.Use(RequestID, RequestLog)
	flushed := false
	r.Get("/api/things/{id}", func(w http.ResponseWriter, req *http.Request) {
		f, ok := w.(http.Flusher)
		if ok {
			f.Flush()
			flushed = true
		}
		w.Write([]byte("ok"))
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/things/6543a1b2c3d4?token=SECRETVALUE&q=maria", nil))
	line := buf.String()
	if !flushed {
		t.Error("the response writer lost http.Flusher")
	}
	for _, leak := range []string{"SECRETVALUE", "maria", "6543a1b2c3d4", "token="} {
		if strings.Contains(line, leak) {
			t.Errorf("the request log leaked %q: %s", leak, line)
		}
	}
	if !strings.Contains(line, "/api/things/{id}") || !strings.Contains(line, " 200 ") {
		t.Errorf("the request log lacks the route or status: %s", line)
	}
}

// The numbers a dashboard sees carry the route pattern and the status class, never the real address (ids, search words, one-time tokens).
func TestRequestsAreCountedByRoutePatternNotAddress(t *testing.T) {
	old := log.Writer()
	log.SetOutput(&bytes.Buffer{})
	defer log.SetOutput(old)

	r := chi.NewRouter()
	r.Use(RequestID, RequestLog)
	r.Get("/api/metered/{id}", func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(http.StatusTeapot) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/metered/SECRET-ID-123?token=ONE-TIME", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/nothing/here/SECRET-ID-123", nil))

	var out bytes.Buffer
	metrics.Default.Write(&out)
	text := out.String()
	for _, want := range []string{`route="/api/metered/{id}"`, `class="4xx"`, `route="unmatched"`} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	for _, leak := range []string{"SECRET-ID-123", "ONE-TIME"} {
		if strings.Contains(text, leak) {
			t.Errorf("metrics contain %q", leak)
		}
	}
}
