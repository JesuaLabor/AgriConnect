package secret

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func newKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestSealOpenRoundTripAndBinding(t *testing.T) {
	r, err := NewRing(newKey(t), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Seal([]byte("sk-secret-value"), "tenant-A")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(s.Ciphertext, []byte("sk-secret")) {
		t.Error("the ciphertext contains the plaintext")
	}
	if got, err := r.Open(s, "tenant-A"); err != nil || string(got) != "sk-secret-value" {
		t.Errorf("round trip: %q %v", got, err)
	}
	// bound to its owner: the same bytes under another tenant do not open
	if _, err := r.Open(s, "tenant-B"); err == nil {
		t.Error("a ciphertext opened for another owner")
	}
	// tampering is detected
	bad := s
	bad.Ciphertext = append([]byte{}, s.Ciphertext...)
	bad.Ciphertext[0] ^= 1
	if _, err := r.Open(bad, "tenant-A"); err == nil {
		t.Error("a tampered ciphertext opened")
	}
	// two seals of the same value differ (fresh nonce)
	s2, _ := r.Seal([]byte("sk-secret-value"), "tenant-A")
	if bytes.Equal(s.Nonce, s2.Nonce) || bytes.Equal(s.Ciphertext, s2.Ciphertext) {
		t.Error("nonce reused")
	}
}

func TestRotationAndConfiguration(t *testing.T) {
	if r, err := NewRing("", ""); r != nil || err != ErrNotConfigured {
		t.Errorf("unset key: %v %v", r, err)
	}
	if _, err := (*Ring)(nil).Seal([]byte("x"), "a"); err != ErrNotConfigured {
		t.Errorf("nil ring seals: %v", err)
	}
	for _, bad := range []string{"not base64!!", base64.StdEncoding.EncodeToString([]byte("too short"))} {
		if _, err := NewRing(bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	oldKey, newK := newKey(t), newKey(t)
	oldRing, _ := NewRing(oldKey, "")
	sealed, _ := oldRing.Seal([]byte("value"), "t")

	newRing, err := NewRing(newK, oldKey) // rotation: new key current, old key still opens
	if err != nil {
		t.Fatal(err)
	}
	if got, err := newRing.Open(sealed, "t"); err != nil || string(got) != "value" {
		t.Fatalf("old value under the new ring: %v", err)
	}
	if sealed.Version == newRing.Current() {
		t.Error("the stored version should differ from the current key, so it gets re-sealed")
	}
	resealed, _ := newRing.Seal([]byte("value"), "t")
	if resealed.Version != newRing.Current() {
		t.Error("re-sealed value not under the current key")
	}
	// without the old key in the ring the old value is unreadable
	onlyNew, _ := NewRing(newK, "")
	if _, err := onlyNew.Open(sealed, "t"); err != ErrUnknownKey {
		t.Errorf("old key gone: %v", err)
	}
}
