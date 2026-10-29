package psgc

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	parenRe = regexp.MustCompile(`\([^)]*\)`)
	wordsRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// abbreviations written in full, so "Sto. Tomas" and "Santo Tomas" are the same place.
var abbreviations = map[string]string{"sto": "santo", "sta": "santa", "ste": "sainte", "mt": "mount", "gen": "general", "pres": "presidente"}

// Normalize folds a place name for comparing and searching: lower case, accents removed (n with tilde becomes n),
// text in brackets and the words "city" and "of" dropped ("City of Manila", "Manila" and "Manila City" agree),
// punctuation removed and common abbreviations written out.
func Normalize(s string) string {
	d := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	t := parenRe.ReplaceAllString(b.String(), " ")
	t = wordsRe.ReplaceAllString(t, " ")
	var out []string
	for _, w := range strings.Fields(t) {
		if w == "city" || w == "of" {
			continue
		}
		if full, ok := abbreviations[w]; ok {
			w = full
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}
