package logmask

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	for in, want := range map[string]string{
		"sent to maria.santos@gmail.com via Brevo":                   "sent to m***@gmail.com via Brevo",
		"call +63 917 123 4567 now":                                  "call [number] now",
		"phone 09171234567.":                                         "phone [number].",
		"/reset-password?token=abcdef1234567890":                     "/reset-password?token=[hidden]",
		"Authorization: Bearer eyJhbGciOi.payload.sig":               "Authorization: [hidden]",
		"user 12345 failed in 38ms with status 401":                  "user 12345 failed in 38ms with status 401",
		"created_at 2026-11-02T10:11:12 id 6543a1b2c3d4e5f607182930": "created_at 2026-11-02T10:11:12 id 6543a1b2c3d4e5f607182930",
	} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriterMasksTheStandardLogger(t *testing.T) {
	var buf bytes.Buffer
	l := log.New(Writer{&buf}, "", 0)
	l.Printf("could not send to %s", "juan@example.ph")
	if strings.Contains(buf.String(), "juan@") || !strings.Contains(buf.String(), "j***@example.ph") {
		t.Errorf("log line: %q", buf.String())
	}
}

func TestRedactOnlyTouchesAddressesAndNumbers(t *testing.T) {
	in := "Write to maria@example.ph or call 0917 123 4567. The key point is 1,500 pesos for 20 kg of rice, order 6543a1b2c3d4e5f607182930."
	want := "Write to [e-mail removed] or call [number removed]. The key point is 1,500 pesos for 20 kg of rice, order 6543a1b2c3d4e5f607182930."
	if got := Redact(in); got != want {
		t.Errorf("Redact = %q", got)
	}
}
