package service

import "strings"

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
