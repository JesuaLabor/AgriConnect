package service

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

func splitJWT(tok string) []string { return strings.Split(tok, ".") }

func decodeClaims(part string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
