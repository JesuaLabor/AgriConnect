// Package privacy holds the privacy notice shown to members and the version people consent to. Raise Version whenever the text changes in a
// way that needs people to accept it again: everyone who accepted an older version must accept the new one before using the app.
package privacy

import _ "embed"

// Version is the current notice version.
const Version = 5

//go:embed notice.txt
var text string

// Text returns the notice. Lines starting with "# " are headings; the rest are paragraphs.
func Text() string { return text }
