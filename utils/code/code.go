// Package code recognises and splits wcp-host codes: p<n> (permanent),
// t<n> (temporary) and s<6 chars> (public share), optionally addressed
// as <user>/<code>. Codes are lowercase; matching ignores case.
package code

import (
	"regexp"
	"strings"
)

// codeRE matches the codes the server issues, so a plain word is not
// mistaken for one. Share codes had 5 characters before v0.1.2; those
// still match until they expire.
var codeRE = regexp.MustCompile(`^(?i:p[0-9]+|t[0-9]+|s[0-9a-z]{5,6})$`)

// Public functions

// IsWcpHostCode reports whether candidate is shaped like a server code.
func IsWcpHostCode(candidate string) bool {
	return codeRE.MatchString(candidate)
}

// SplitWcpHostCode splits a wcp-host addressing string on its first
// "/" into a username and the bare code — "<user>/<code>" is the
// explicit form; hasUser is false for a bare code, which the caller
// resolves against a stored default user instead.
func SplitWcpHostCode(candidate string) (user, bareCode string, hasUser bool) {
	if i := strings.Index(candidate, "/"); i >= 0 {
		return candidate[:i], candidate[i+1:], true
	}
	return "", candidate, false
}
