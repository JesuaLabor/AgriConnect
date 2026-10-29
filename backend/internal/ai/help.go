package ai

import _ "embed"

//go:embed help/platform.md
var helpText string

//go:embed help/member.md
var memberHelpText string

// HelpText is the curated description of the platform that goes into the assistant's prompt. It is small enough not to
// need a search index. Update it whenever a feature changes.
func HelpText() string { return helpText }

// MemberHelpText is the description of the platform for farmers, buyers and suppliers.
func MemberHelpText() string { return memberHelpText }
