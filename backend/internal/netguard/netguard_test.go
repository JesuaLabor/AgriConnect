package netguard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestBlockedAddresses(t *testing.T) {
	for _, bad := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0",
		"::1", "::", "fc00::1", "fd12::1", "fe80::1", "ff02::1", "224.0.0.1", "::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:100.64.0.1", "::ffff:192.0.0.9", "::ffff:198.18.0.1",
	} {
		if !Blocked(netip.MustParseAddr(bad)) {
			t.Errorf("%s allowed", bad)
		}
	}
	for _, ok := range []string{"8.8.8.8", "1.1.1.1", "172.32.0.1", "100.128.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if Blocked(netip.MustParseAddr(ok)) {
			t.Errorf("%s blocked", ok)
		}
	}
}

func TestValidateURL(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []string{
		"", "api.example.com", "ftp://api.example.com", "http://api.example.com", "https://", "https://user:pw@api.example.com",
		"https://127.0.0.1/v1", "https://localhost/v1", "https://[::1]/v1", "https://10.0.0.5", "https://169.254.169.254/latest/meta-data",
		"https://[::ffff:10.0.0.1]/", "https://100.64.0.9", "https://metadata.internal/",
	} {
		if _, err := ValidateURL(ctx, bad, false); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if u, err := ValidateURL(ctx, " https://8.8.8.8/v1?x=1#f ", false); err != nil || u.String() != "https://8.8.8.8/v1" {
		t.Errorf("a public IP literal: %v %v", u, err)
	}
	// the bypass exists for tests only and still wants a well-formed address
	if _, err := ValidateURL(ctx, "http://127.0.0.1:9999/v1", true); err != nil {
		t.Errorf("allowPrivate: %v", err)
	}
	if _, err := ValidateURL(ctx, "ftp://127.0.0.1", true); err == nil {
		t.Error("allowPrivate accepted ftp")
	}
}

func TestClientRefusesPrivateTargetsAtConnectTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close() // listens on 127.0.0.1

	req, _ := http.NewRequest("GET", srv.URL, nil)
	if _, err := NewClient(false).Do(req); err == nil || !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("connected to loopback: %v", err)
	}
	res, err := NewClient(true).Do(req)
	if err != nil {
		t.Fatalf("allowPrivate: %v", err)
	}
	res.Body.Close()
}

func TestClientDoesNotFollowRedirectsOrUseAProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("internal")) }))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer redirector.Close()

	c := NewClient(true)
	res, err := c.Get(redirector.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Errorf("a redirect was followed: %d", res.StatusCode)
	}
	if tr := c.Transport.(*http.Transport); tr.Proxy != nil {
		t.Error("the client may use a proxy, which would hide the target from the dial check")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if tr := NewClient(false).Transport.(*http.Transport); tr.Proxy != nil {
		t.Error("environment proxy honoured")
	}
}
