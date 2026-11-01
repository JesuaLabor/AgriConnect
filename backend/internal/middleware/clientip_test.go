package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func clientOf(t *testing.T, remote string, headers map[string]string) string {
	t.Helper()
	var got string
	h := ClientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = hostOf(r.RemoteAddr) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = remote
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIPTrustsHeadersOnlyFromTrustedProxies(t *testing.T) {
	t.Cleanup(func() { _ = SetTrustedProxies("") })

	_ = SetTrustedProxies("")
	if got := clientOf(t, "203.0.113.9:5000", map[string]string{"X-Forwarded-For": "1.2.3.4", "CF-Connecting-IP": "1.2.3.4"}); got != "203.0.113.9" {
		t.Errorf("no trusted proxy: forged header believed (%s)", got)
	}

	if err := SetTrustedProxies("10.0.0.0/8, 192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, remote string
		h            map[string]string
		want         string
	}{
		{"untrusted peer ignores headers", "203.0.113.9:1", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "203.0.113.9"},
		{"trusted peer, forwarded client", "10.1.1.1:1", map[string]string{"X-Forwarded-For": "198.51.100.7"}, "198.51.100.7"},
		{"client-prepended entries are ignored", "10.1.1.1:1", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7, 10.2.2.2"}, "198.51.100.7"},
		{"cloudflare header from a trusted peer", "192.0.2.1:1", map[string]string{"CF-Connecting-IP": "198.51.100.8"}, "198.51.100.8"},
		{"malformed entry is not guessed", "10.1.1.1:1", map[string]string{"X-Forwarded-For": "198.51.100.7, garbage"}, "10.1.1.1"},
		{"no headers", "10.1.1.1:1", nil, "10.1.1.1"},
		{"ipv6", "[2001:db8::1]:1", nil, "2001:db8::1"},
	}
	for _, c := range cases {
		if got := clientOf(t, c.remote, c.h); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if SetTrustedProxies("not-an-ip") == nil {
		t.Error("a bad entry was accepted")
	}
}
