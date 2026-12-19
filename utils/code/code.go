// Package code implements wcp's short-code format: a single prefix
// character that encodes both the backend and the file extension,
// followed by the server-assigned id.
package code

import "strings"

// Backend identifies which upload backend a code was issued by.
type Backend string

const (
	Litterbox Backend = "litterbox"
	Catbox    Backend = "catbox"
	// WcpHost codes (P<n>/T<slot><seq>/W<4 chars>) never go through
	// EncodeID/DecodeCode below — they're per-user, issued directly by
	// the server, and need a username to resolve. See
	// IsWcpHostCode/SplitWcpHostCode.
	WcpHost Backend = "wcp-host"
)

// IsWcpHostCode reports whether candidate is shaped like a wcp-host
// code — leading P/T/W, not one of EncodeID's lowercase/uppercase
// extension letters or the "0"/"1" escape prefixes.
func IsWcpHostCode(candidate string) bool {
	return len(candidate) > 0 &&
		(candidate[0] == 'P' || candidate[0] == 'T' || candidate[0] == 'W')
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

// extTable maps a prefix letter's position to an extension; index 0 is
// "no extension". Order is fixed — it's the wire format, not a lookup
// table that can be reordered.
var extTable = []string{
	"", "txt", "md", "log", "json", "yaml", "csv", "conf", "sh", "py",
	"png", "jpg", "pdf", "zip", "gz",
}

// Public functions

// EncodeID builds a short code from a server id and the backend it came
// from. "a-o" (litterbox) and "A-O" (catbox) carry a tracked extension in
// the letter itself; "0"/"1" escape to a literal ".ext" when the
// extension isn't in extTable.
func EncodeID(idFull string, backend Backend) string {
	base, ext := splitExt(idFull)
	for i, e := range extTable {
		if e == ext {
			return string(prefixLetter(i, backend)) + base
		}
	}
	if backend == Catbox {
		return "1" + base + "." + ext
	}
	return "0" + base + "." + ext
}

// DecodeCode reverses EncodeID. ok is false for an empty candidate or a
// prefix letter past the end of extTable.
func DecodeCode(candidate string) (backend Backend, id string, ok bool) {
	if candidate == "" {
		return "", "", false
	}
	letter := candidate[0]
	rest := candidate[1:]

	if letter == '0' || letter == '1' {
		if letter == '0' {
			return Litterbox, rest, true
		}
		return Catbox, rest, true
	}

	i, backend, ok := extIndex(letter)
	if !ok || i >= len(extTable) {
		return "", "", false
	}

	ext := extTable[i]
	if ext == "" {
		return backend, rest, true
	}
	return backend, rest + "." + ext, true
}

// Helpers

// splitExt splits on the last dot, matching EncodeID's own convention —
// the id side of a code may itself contain dots.
func splitExt(idFull string) (base, ext string) {
	i := strings.LastIndex(idFull, ".")
	if i < 0 {
		return idFull, ""
	}
	return idFull[:i], idFull[i+1:]
}

func prefixLetter(i int, backend Backend) byte {
	if backend == Catbox {
		return byte('A' + i)
	}
	return byte('a' + i)
}

func extIndex(letter byte) (i int, backend Backend, ok bool) {
	switch {
	case letter >= 'a' && letter <= 'z':
		return int(letter - 'a'), Litterbox, true
	case letter >= 'A' && letter <= 'Z':
		return int(letter - 'A'), Catbox, true
	default:
		return 0, "", false
	}
}
