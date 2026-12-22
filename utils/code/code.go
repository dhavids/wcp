// Package code recognises and splits wcp-host codes: p<n> (permanent),
// day codes such as 20c (temporary: the third upload on the server's
// 20th day), the older t<n>
// temporary codes and s<6 chars> (public share), optionally addressed
// as <user>/<code>. Codes are lowercase; matching ignores case.
package code

import (
	"regexp"
	"strconv"
	"strings"
)

// codeRE matches the codes the server issues, so a plain word is not
// mistaken for one. Share codes had 5 characters before v0.1.2; those
// still match until they expire.
var codeRE = regexp.MustCompile(`^(?i:p[0-9]+|t[0-9]+|s[0-9a-z]{5,6}|b[2-5])$`)

// Public functions

// IsWcpHostCode reports whether candidate is shaped like a server code.
func IsWcpHostCode(candidate string) bool {
	if codeRE.MatchString(candidate) {
		return true
	}
	_, _, ok := ParseDayCode(candidate)
	return ok
}

// ParseDayCode splits a temporary code into its day, counted from 1 on
// the day the server started, and its upload number on that day,
// written as letters: a is 1, z is 26, aa is 27.
func ParseDayCode(candidate string) (day, n int, ok bool) {
	c := strings.ToLower(candidate)
	i := strings.IndexFunc(c, func(r rune) bool { return r < '0' || r > '9' })
	if i < 1 || i > 6 || c[0] == '0' || len(c)-i > 4 {
		return 0, 0, false
	}
	day, _ = strconv.Atoi(c[:i])
	for _, r := range c[i:] {
		if r < 'a' || r > 'z' {
			return 0, 0, false
		}
		n = n*26 + int(r-'a') + 1
	}
	return day, n, true
}

// FormatDayCode builds the temporary code for upload n on day.
func FormatDayCode(day, n int) string {
	var letters []byte
	for ; n > 0; n = (n - 1) / 26 {
		letters = append([]byte{byte('a' + (n-1)%26)}, letters...)
	}
	return strconv.Itoa(day) + string(letters)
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
