// Package authtoken issues the short-lived tokens of the two-step sign-in: an MFA challenge (password accepted, code still
// needed) and an enrollment token (the person must set up MFA before anything else). They are signed with a key derived from
// the JWT secret, not with the secret itself, so the access-token middleware rejects them on signature alone: they can never
// open a normal route, whatever their claims say.
package authtoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Token types.
const (
	Challenge = "mfa_challenge"
	Enroll    = "mfa_enroll"
)

func key(jwtSecret string) []byte {
	m := hmac.New(sha256.New, []byte(jwtSecret))
	m.Write([]byte("agriconnect/mfa-token/v1"))
	return m.Sum(nil)
}

// Issue signs a token of the given type for userID, valid for ttl.
func Issue(jwtSecret, userID, typ string, ttl time.Duration) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID, "typ": typ, "iat": now.Unix(), "exp": now.Add(ttl).Unix(),
	}).SignedString(key(jwtSecret))
}

// Parse verifies a token of the wanted type and returns the user id.
func Parse(jwtSecret, raw, typ string) (string, error) {
	tok, err := jwt.Parse(raw, func(*jwt.Token) (interface{}, error) { return key(jwtSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return "", errors.New("invalid or expired token")
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok || claims["typ"] != typ {
		return "", errors.New("wrong token type")
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return "", errors.New("invalid token")
	}
	return sub, nil
}
