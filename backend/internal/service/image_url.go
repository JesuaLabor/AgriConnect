package service

import (
	"errors"
	"strings"
)

// normalizeImagePrefixes cleans the list of places this app's uploads live. A prefix ends with a slash, so that "https://cdn.example" cannot
// match "https://cdn.example.evil.com/x".
func normalizeImagePrefixes(prefixes []string) []string {
	var out []string
	for _, p := range prefixes {
		if p = strings.TrimSpace(p); p != "" {
			if !strings.HasSuffix(p, "/") {
				p += "/"
			}
			out = append(out, p)
		}
	}
	return out
}

// isOwnImage reports whether url is a picture served from this app's own storage (a cover must not point at somebody else's server, which
// would reveal who looked at the page).
func isOwnImage(prefixes []string, url string) bool {
	if len(url) > 500 || strings.Contains(url, "..") || strings.ContainsAny(url, " \t\r\n\\\"'<>") {
		return false
	}
	for _, p := range prefixes {
		if strings.HasPrefix(url, p) && len(url) > len(p) {
			return true
		}
	}
	return false
}

// ErrBadUploadURL is returned for a picture address that is not one of this app's own uploads.
var ErrBadUploadURL = errors.New("the picture must be one uploaded to AgriConnect")

// uploadURLs checks the picture addresses a client sends (a payment proof, a payment QR code, a program picture): only this app's own
// storage. Anything else would show other people a picture from a stranger's server (revealing who looked), or a link they would
// follow to a page of the sender's choosing. The zero value accepts this server's /uploads/ path only.
type uploadURLs struct{ prefixes []string }

// SetImagePrefixes lists the places this app's uploads live (the local path, the R2 public address, Cloudinary).
func (u *uploadURLs) SetImagePrefixes(prefixes ...string) {
	u.prefixes = normalizeImagePrefixes(prefixes)
}

// check accepts an empty address or one of our own.
func (u uploadURLs) check(url string) error {
	if url == "" {
		return nil
	}
	p := u.prefixes
	if len(p) == 0 {
		p = []string{"/uploads/"}
	}
	if !isOwnImage(p, url) {
		return ErrBadUploadURL
	}
	return nil
}

func (u uploadURLs) checkPtr(url *string) error {
	if url == nil {
		return nil
	}
	return u.check(*url)
}
