package privatefile

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLinksAreSignedExpireAndCannotBeMoved(t *testing.T) {
	SetKey("a-long-test-secret-a-long-test-secret")
	id := strings.Repeat("a1", 12)
	now := time.Now()
	signed := SignAt(Prefix+id, now)
	u, _ := url.Parse(signed)
	if u.Path != Prefix+id || u.Query().Get("sig") == "" {
		t.Fatalf("signed: %q", signed)
	}
	exp, sig := u.Query().Get("exp"), u.Query().Get("sig")
	if !Verify(id, exp, sig, now.Add(LinkLife-time.Second)) {
		t.Error("a fresh link was refused")
	}
	if Verify(id, exp, sig, now.Add(LinkLife+2*time.Second)) {
		t.Error("an expired link worked")
	}
	other := strings.Repeat("b2", 12)
	if Verify(other, exp, sig, now) {
		t.Error("a link worked for another file")
	}
	last := "0"
	if strings.HasSuffix(sig, "0") { // the changed signature must really differ (it was the same one time in 64)
		last = "1"
	}
	if Verify(id, exp, sig[:len(sig)-1]+last, now) || Verify(id, exp, "", now) {
		t.Error("a changed signature worked")
	}
	if Verify(id, "9999999999", sig, now) {
		t.Error("a link with a longer life but the old signature worked")
	}
	SetKey("another-secret-another-secret-1234")
	if Verify(id, exp, sig, now) {
		t.Error("a link signed with another key worked")
	}
}

func TestOnlyPrivateAddressesAreRecognisedAndSigned(t *testing.T) {
	SetKey("a-long-test-secret-a-long-test-secret")
	id := strings.Repeat("0f", 12)
	for in, want := range map[string]bool{Prefix + id: true, Prefix + id + "?exp=1&sig=x": true, Prefix + id + "#x": true, Prefix + "zzzz": false, Prefix + id + "0": false,
		"/uploads/x.png": false, "https://evil.example" + Prefix + id: false, "": false, "/api/files/../" + id: false} {
		if _, ok := ID(in); ok != want {
			t.Errorf("ID(%q) = %v, want %v", in, ok, want)
		}
	}
	if got := Stored(Prefix + id + "?exp=1&sig=abc"); got != Prefix+id {
		t.Errorf("Stored = %q", got)
	}
	if Sign("/uploads/x.png") != "/uploads/x.png" || Sign("") != "" {
		t.Error("a public address was changed")
	}
}
