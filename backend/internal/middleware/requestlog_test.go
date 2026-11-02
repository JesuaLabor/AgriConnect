package middleware

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
