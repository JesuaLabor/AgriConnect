// Package logmask keeps personal data and credentials out of the server log. Everything written through the standard
// logger passes through Writer, so a message that carries an e-mail address, a phone number or a token in a link is
// shortened before it reaches the log, whoever wrote the message.
package logmask

import (
	"io"
	"regexp"
)

var (
	email = regexp.MustCompile(`([A-Za-z0-9._%+\-])[A-Za-z0-9._%+\-]*@([A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)+)`)
	// a value after token=, key=, secret=, password= or a Bearer word (links, headers, form bodies)
	secretParam = regexp.MustCompile(`(?i)\b(token|key|secret|password|code|authorization)(=|:\s*|\s+)(bearer\s+)?[A-Za-z0-9._~+/\-]{6,}`)
	// 9 to 15 digits, optionally with a leading + and separators (phone numbers, account numbers)
	phone = regexp.MustCompile(`(?:\+|\b)\d(?:[\s\-().]?\d){8,14}\b`)
)

// Mask returns s with e-mail addresses reduced to their first letter and domain, phone-like numbers hidden and secret values removed.
func Mask(s string) string {
	s = secretParam.ReplaceAllString(s, "${1}${2}[hidden]")
	s = email.ReplaceAllString(s, "${1}***@${2}")
	s = phone.ReplaceAllString(s, "[number]")
	return s
}

// Redact hides e-mail addresses and phone numbers in text that is about to be stored (assistant conversations), without touching other
// words. Mask is for logs and is far more aggressive.
func Redact(s string) string {
	s = email.ReplaceAllString(s, "[e-mail removed]")
	return phone.ReplaceAllString(s, "[number removed]")
}

// Writer masks every write before passing it on.
type Writer struct{ W io.Writer }

// Write implements io.Writer. The reported length is the caller's, so the logger never sees a short write.
func (m Writer) Write(p []byte) (int, error) {
	if _, err := m.W.Write([]byte(Mask(string(p)))); err != nil {
		return 0, err
	}
	return len(p), nil
}
