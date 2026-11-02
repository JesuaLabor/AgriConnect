package repository

import "regexp"

// MaxSearchRunes caps the text that goes into a regular-expression search: a long pattern makes every search scan slower, and no real
// crop, place or name needs more.
const MaxSearchRunes = 80

// QuoteSearch makes user text a literal (no regular-expression operators) and cuts it to MaxSearchRunes. Every $regex built from a
// request goes through it.
func QuoteSearch(s string) string {
	if r := []rune(s); len(r) > MaxSearchRunes {
		s = string(r[:MaxSearchRunes])
	}
	return regexp.QuoteMeta(s)
}
