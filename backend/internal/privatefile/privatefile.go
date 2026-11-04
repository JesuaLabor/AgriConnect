// Package privatefile is the address scheme of private pictures (payment proofs and payment QR codes). They are not served from the public
// /uploads folder: they are stored sealed in the database and opened through /api/files/{id} with a link that expires. A record keeps the
// plain address (/api/files/<id>); every answer that shows the record to a person who may see it carries a link signed for thirty minutes,
// so an address copied from a screenshot, a log or a browser history stops working.
package privatefile

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"sync/atomic"
	"time"
)

// Prefix is where private pictures are opened.
const Prefix = "/api/files/"

// LinkLife is how long a signed link works.
const LinkLife = 30 * time.Minute

var key atomic.Pointer[[]byte]

// SetKey derives the link-signing key from the server's JWT secret (a different key for a different purpose). Without it links are
// not signed, which only happens in tests that do not exercise this.
func SetKey(secret string) {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("agriconnect private picture links v1"))
	k := m.Sum(nil)
	key.Store(&k)
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)

// ID returns the file id of a private address (with or without a query), or false if u is anything else.
func ID(u string) (string, bool) {
	if len(u) < len(Prefix)+24 || u[:len(Prefix)] != Prefix {
		return "", false
	}
	rest := u[len(Prefix):]
	if i := indexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	if !idPattern.MatchString(rest) {
		return "", false
	}
	return rest, true
}

func indexAny(s, chars string) int {
	for i := 0; i < len(s); i++ {
		for j := 0; j < len(chars); j++ {
			if s[i] == chars[j] {
				return i
			}
		}
	}
	return -1
}

// Stored is the address as a record keeps it: a private address loses its signature; anything else is unchanged.
func Stored(u string) string {
	if id, ok := ID(u); ok {
		return Prefix + id
	}
	return u
}

func mac(id string, exp int64) string {
	k := key.Load()
	if k == nil {
		return ""
	}
	m := hmac.New(sha256.New, *k)
	m.Write([]byte(id + "." + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// Sign returns a private address with a link valid for LinkLife; other addresses, and addresses when no key is set, come back unchanged.
func Sign(u string) string { return SignAt(u, time.Now()) }

// SignAt is Sign for a given moment (tests).
func SignAt(u string, now time.Time) string {
	id, ok := ID(u)
	if !ok {
		return u
	}
	exp := now.Add(LinkLife).Unix()
	sig := mac(id, exp)
	if sig == "" {
		return Prefix + id
	}
	q := url.Values{"exp": {strconv.FormatInt(exp, 10)}, "sig": {sig}}
	return Prefix + id + "?" + q.Encode()
}

// Verify checks a link's signature and expiry.
func Verify(id, exp, sig string, now time.Time) bool {
	e, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || !idPattern.MatchString(id) || now.Unix() > e {
		return false
	}
	want := mac(id, e)
	return want != "" && hmac.Equal([]byte(want), []byte(sig))
}
