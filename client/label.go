package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/config"
)

const (
	// previewLen is how many characters of a text upload its label keeps.
	previewLen = 25

	// nameWidth is the width of `wcp check`'s name column.
	nameWidth = 28
)

// sealLabel encrypts labelText with the stored key, or returns ""
// when no key is stored.
func sealLabel(raw []byte, fileName string) string {
	key, err := config.ReadStoredKey()
	if err != nil || key == "" {
		return ""
	}
	sealed, err := cipher.Encrypt([]byte(labelText(raw, fileName)), key)
	if err != nil {
		return ""
	}
	return sealed
}

// labelText is what a listing shows for an upload, as
// "<kind>:<size>:<value>": kind is name (a file's name), text (the
// text's start on one line) or data (bytes that are not text).
func labelText(raw []byte, fileName string) string {
	kind, value := "name", fileName
	if fileName == "" {
		kind, value = "data", ""
		// The preview needs only the start; a cut rune at its end drops out
		head := strings.ToValidUTF8(string(raw[:min(len(raw), 1024)]), "")
		if utf8.Valid(raw) {
			kind, value = "text", preview(head)
		}
	}
	return kind + ":" + strconv.Itoa(len(raw)) + ":" + value
}

// openLabel returns the name and size `wcp check` shows for row: its
// label opened with key, else the server's file name and stored size.
func openLabel(row backend.WcpHostCheckRow, key string) (name string, size int64) {
	if row.Label == "" {
		switch row.Filename {
		case "", "paste.txt", "stdin.txt":
			return "text", row.Size
		}
		return row.Filename, row.Size
	}
	if key == "" {
		return "(encrypted)", row.Size
	}
	plain, err := cipher.Decrypt(row.Label, key)
	if err != nil {
		return "(another key)", row.Size
	}
	return parseLabel(plain, row.Size)
}

// parseLabel reads an opened label into a name to show and the size,
// keeping fallback when the label holds none.
func parseLabel(plain []byte, fallback int64) (name string, size int64) {
	parts := strings.SplitN(string(plain), ":", 3)
	if len(parts) != 3 {
		return "(unreadable)", fallback
	}
	size, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		size = fallback
	}
	switch parts[0] {
	case "name":
		return parts[2], size
	case "text":
		return `"` + parts[2] + `"`, size
	}
	return "data", size
}

// fitName pads or cuts name to nameWidth characters, keeping a short
// extension visible when it cuts.
func fitName(name string) string {
	runes := []rune(name)
	if len(runes) <= nameWidth {
		return name + strings.Repeat(" ", nameWidth-len(runes))
	}
	ext := []rune(filepath.Ext(name))
	if len(ext) > 6 || strings.HasPrefix(name, `"`) {
		ext = nil
	}
	return string(runes[:nameWidth-1-len(ext)]) + "…" + string(ext)
}

// preview puts text on one line and cuts it to previewLen characters.
func preview(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= previewLen {
		return string(runes)
	}
	return string(runes[:previewLen]) + "…"
}
