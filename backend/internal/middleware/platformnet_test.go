package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlatformNetworksLetOnlyListedClientsIn(t *testing.T) {
	defer SetPlatformNetworks("")
	h := PlatformNetworks(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	code := func(remote string) int {
		req := httptest.NewRequest("GET", "/api/platform/tenants", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code("203.0.113.9:5000") != 200 {
		t.Error("with no limit set a client was refused")
	}
	if err := SetPlatformNetworks("198.51.100.0/24, 203.0.113.7"); err != nil {
		t.Fatal(err)
	}
	for remote, want := range map[string]int{"198.51.100.200:1": 200, "203.0.113.7:1": 200, "203.0.113.8:1": 404, "10.0.0.1:1": 404, "[2001:db8::1]:1": 404, "garbage": 404} {
		if got := code(remote); got != want {
			t.Errorf("%s -> %d, want %d", remote, got, want)
		}
	}
	if SetPlatformNetworks("not-an-address") == nil {
		t.Error("a bad entry was accepted")
	}
}
