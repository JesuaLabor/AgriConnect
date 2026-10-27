package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

func TestAuditMetaIP(t *testing.T) {
	for remote, want := range map[string]string{
		"203.0.113.7:5555": "203.0.113.7",
		"203.0.113.7":      "203.0.113.7", // RealIP can leave a bare address
		"[2001:db8::1]:80": "2001:db8::1",
		"2001:db8::1":      "2001:db8::1",
	} {
		var got models.AuditMeta
		h := AuditMeta(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = models.AuditMetaFrom(r.Context()) }))
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = remote
		req.Header.Set("User-Agent", "ua")
		h.ServeHTTP(httptest.NewRecorder(), req)
		if got.IP != want || got.UserAgent != "ua" {
			t.Errorf("%s: ip=%q ua=%q, want %q", remote, got.IP, got.UserAgent, want)
		}
	}
}
