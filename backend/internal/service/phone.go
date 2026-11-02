package service

import (
	"errors"
	"strings"
)

// ErrBadPhone is returned for a phone number that is neither a Philippine nor an international (E.164) number.
var ErrBadPhone = errors.New("enter a valid phone number, for example 0917 123 4567 or +63 917 123 4567")

// normalizePhone writes a phone number in E.164 ("+639171234567") so that the same number typed differently is the same number. Philippine
// mobile numbers may be written 09171234567, 9171234567, 639171234567 or +639171234567; other countries must start with "+". An empty
// string is "no number". Spaces, dashes, dots and brackets are ignored.
func normalizePhone(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	plus := strings.HasPrefix(s, "+")
	var d strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			d.WriteRune(r)
		case strings.ContainsRune(" -.()+", r):
		default:
			return "", ErrBadPhone
		}
	}
	digits := d.String()
	switch {
	case !plus && len(digits) == 11 && strings.HasPrefix(digits, "09"):
		return "+63" + digits[1:], nil
	case !plus && len(digits) == 10 && strings.HasPrefix(digits, "9"):
		return "+63" + digits, nil
	case !plus && len(digits) == 12 && strings.HasPrefix(digits, "639"):
		return "+" + digits, nil
	case plus && len(digits) >= 8 && len(digits) <= 15 && digits[0] != '0':
		return "+" + digits, nil
	}
	return "", ErrBadPhone
}

// ErrPhoneTaken is returned when another account already uses the number (it does not say whose).
var ErrPhoneTaken = errors.New("that phone number is already used by another account")
