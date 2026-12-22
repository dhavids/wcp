package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/clipboard"
	"wcp/utils/config"
)

// outputSink is how a successful plain-text retrieval gets delivered.
// It never applies to a file-shaped retrieval (one carrying a
// wcp-name header) — those are always saved to disk, same as always.
type outputSink func([]byte)

// pngMagic starts every PNG file.
var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// stdoutSink is `wcp <code>`'s own behavior — print to stdout.
func stdoutSink(data []byte) {
	emitText(data)
}

// clipboardSink is wcpv's behavior for a code that resolves to text:
// copy it instead of printing it. Falls back to printing (with a
// warning) if the clipboard can't be reached, so the content is never
// just lost.
func clipboardSink(data []byte) {
	if err := clipboard.Copy(string(data)); err != nil {
		printWarn("could not reach the clipboard (" + clipboard.Hint() +
			") — printing instead")
		emitText(data)
		return
	}
	printInfo("copied to clipboard")
}

// base64Body matches check_encrypted's charset check: once the
// "Salted__" marker (base64 "U2FsdGVkX1") is seen, the rest of the body
// must be base64 for it to be treated as our ciphertext rather than an
// unrelated upload that happens to start the same way.
var base64Body = regexp.MustCompile(`^[A-Za-z0-9+/=\s]*$`)

// Public functions

// implicitRetrieve tries candidate as a code; ok is false when it isn't
// shaped like one, or when it has no key and the server doesn't have it,
// meaning the caller should upload it as text instead.
func implicitRetrieve(
	f *Flags, candidate string, sink outputSink,
) (ok bool, exitCode int) {
	actual := candidate
	encKey := ""
	if i := strings.Index(candidate, "-"); i >= 0 {
		actual = candidate[:i]
		encKey = candidate[i+1:]
	}

	if !looksLikeWcpHostTarget(actual) {
		return false, 0
	}
	return fetchWcpHostCode(f, actual, encKey, f.OutFile, sink, encKey == "")
}

// explicitRetrieve handles `wcp . <code|url>` and `<code|url> -o <file>`
// — it never falls back to uploading, and errors loudly on a miss.
func explicitRetrieve(
	f *Flags, target, retrievalKey, outFile string, sink outputSink,
) int {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return retrieveURLTarget(f, target, retrievalKey, outFile, sink)
	}

	actual := target
	encKey := retrievalKey
	if encKey == "" {
		if i := strings.Index(target, "-"); i >= 0 {
			actual = target[:i]
			encKey = target[i+1:]
		}
	}

	if !looksLikeWcpHostTarget(actual) {
		printError(fmt.Sprintf("'%s' is not a wcp code", target))
		return 1
	}
	return retrieveWcpHostCode(f, actual, encKey, outFile, sink)
}

// Helpers

func retrieveURLTarget(
	f *Flags, target, retrievalKey, outFile string, sink outputSink,
) int {
	// A share link carries its key after "#"
	if base, key, ok := strings.Cut(target, "#"); ok {
		target = base
		if retrievalKey == "" {
			retrievalKey = key
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), backend.DownloadMaxTime)
	defer cancel()

	body, contentType, err := backend.Retrieve(ctx, target)
	if err != nil {
		printError(fmt.Sprintf("failed to fetch %s", target))
		return 1
	}
	return handleRetrievedBody(f, body, retrievalKey, outFile, contentType, target, sink)
}

// handleRetrievedBody decides how to surface a retrieved body: decrypt
// with an explicit key if one came with the code, else fall back to the
// stored key when the body looks like our ciphertext, else treat it as
// plain content — matching retrieve_url/decrypt_and_emit's combined
// behavior in the bash client. sink only affects the plain-text leaf —
// an encrypted, wcp-name-headed retrieval always saves to disk
// regardless, and so does a plain retrieval whose Content-Type isn't
// text/* (matching retrieve_url's own ctype branch, since a plain
// upload carries no wcp-name header to recover a filename from).
func handleRetrievedBody(
	f *Flags, body []byte, explicitKey, outFile, contentType, url string, sink outputSink,
) int {
	if explicitKey != "" {
		return decryptAndEmit(f, explicitKey, body, outFile, sink)
	}
	if !isEncryptedBody(body) {
		return emitPlain(f, body, outFile, contentType, url, sink)
	}

	storedKey := ""
	if !f.NoStoredKey {
		var err error
		storedKey, err = config.ReadStoredKey()
		if err != nil {
			printError(err.Error())
			return 1
		}
	}
	if storedKey == "" {
		printError("this upload is encrypted, but no key is set on this machine")
		printError("run wcp set key <key> with the key from the machine that sent it")
		return 1
	}
	return decryptAndEmit(f, storedKey, body, outFile, sink)
}

// isEncryptedBody reports whether body looks like ciphertext we
// produced — base64 whose decoded form starts "Salted__" — recognising a
// stored-key upload, whose code carries no key.
func isEncryptedBody(body []byte) bool {
	if len(body) < 10 || string(body[:10]) != "U2FsdGVkX1" {
		return false
	}
	return base64Body.MatchString(strings.TrimSpace(string(body)))
}

// decryptAndEmit decrypts body with key, then saves it under its
// wcp-name header or hands it to sink, matching decrypt_and_emit. -o
// and -d both force a save even without a wcp-name header (there's
// nothing to sink if the user explicitly asked for a file); either
// way a save prints nothing but the resulting path.
func decryptAndEmit(
	f *Flags, key string, body []byte, overrideOut string, sink outputSink,
) int {
	plaintext, err := cipher.Decrypt(string(body), key)
	if err != nil {
		printError("could not decrypt — the key may be wrong or the upload corrupted")
		return 1
	}
	return emitPlaintext(f, plaintext, overrideOut, sink)
}

// emitPlaintext saves opened content under its wcp-name header, or
// hands text to sink; -o and -d force a save.
func emitPlaintext(f *Flags, plaintext []byte, overrideOut string, sink outputSink) int {
	firstLine, rest := splitFirstLine(plaintext)
	hasName := strings.HasPrefix(firstLine, "wcp-name:")

	if f.CodeToClipboard && hasName {
		return copyRetrieved(rest, strings.TrimPrefix(firstLine, "wcp-name:"))
	}
	if f.CodeToClipboard {
		return copyRetrieved(plaintext, "")
	}
	if overrideOut == "" && f.DownloadDir == "" && !hasName {
		sink(plaintext)
		return 0
	}

	data, name := plaintext, "download"
	if hasName {
		data, name = rest, strings.TrimPrefix(firstLine, "wcp-name:")
	}
	savedPath, err := saveUnderDownloadDir(f, name, data)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if f.Unzip {
		return unzipSaved(savedPath)
	}
	printInfo(savedPath)
	if f.ToClipboard && bytes.HasPrefix(data, pngMagic) {
		if err := clipboard.CopyImage(data); err != nil {
			printWarn("saved, but could not put the image on the clipboard (" +
				clipboard.Hint() + ")")
		} else {
			printInfo("image copied to clipboard")
		}
	}
	return 0
}

// unzipSaved extracts a saved .zip beside it and removes the zip; any
// other file stays as it is, with a warning.
func unzipSaved(path string) int {
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		printInfo(path)
		printWarn("--unzip: not a .zip, saved as it is")
		return 0
	}
	dir, err := unzipBeside(path)
	if err != nil {
		printInfo(path)
		printError(err.Error())
		return 1
	}
	if err := os.Remove(path); err != nil {
		printWarn("unzipped, but could not remove " + path)
	}
	printInfo(dir)
	return 0
}

// emitPlain delivers a plain (unencrypted) retrieval, matching
// retrieve_url's own branch exactly — a plain upload carries no
// wcp-name header (that's only added when encrypting), so there's no
// filename to recover from the body itself beyond the URL's basename.
// -o/-d force a save even for text/* content, same reasoning as
// decryptAndEmit above. Callers have already ruled out the
// encrypted-body case. A save prints nothing but the resulting path.
func emitPlain(
	f *Flags, body []byte, overrideOut, contentType, url string, sink outputSink,
) int {
	isText := strings.HasPrefix(contentType, "text/")
	if f.CodeToClipboard && isText {
		return copyRetrieved(body, "")
	}
	if f.CodeToClipboard {
		return copyRetrieved(body, path.Base(url))
	}
	if overrideOut == "" && f.DownloadDir == "" && isText {
		sink(body)
		return 0
	}

	fname := path.Base(url)
	if fname == "" || fname == "/" || fname == "." {
		fname = "downloaded_file"
	}
	savedPath, err := saveUnderDownloadDir(f, fname, body)
	if err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(savedPath)
	return 0
}

// copyRetrieved puts a retrieved code's content on the clipboard, saving
// nothing: text as text, an image as an image. name is "" for text.
func copyRetrieved(data []byte, name string) int {
	if len(data) > maxCodeToClipboard {
		printError(fmt.Sprintf("-x: the content is over %s — fetch it with wcp <code>",
			humanSize(maxCodeToClipboard)))
		return 1
	}
	var err error
	switch {
	case name == "":
		err = clipboard.Copy(string(data))
	case bytes.HasPrefix(data, pngMagic):
		err = clipboard.CopyImage(data)
	default:
		printError("-x puts only text or PNG images on the clipboard; " + name +
			" is a file — fetch it with wcp <code>")
		return 1
	}
	if err != nil {
		printError("-x could not reach the clipboard; " + clipboard.Hint())
		return 1
	}
	printInfo("copied to clipboard")
	return 0
}

// emitText prints retrieved text, adding a trailing newline only when
// stdout is a terminal and the content doesn't already end with one.
func emitText(data []byte) {
	os.Stdout.Write(data)
	if isTerminal(os.Stdout) && len(data) > 0 && data[len(data)-1] != '\n' {
		fmt.Println()
	}
}

func splitFirstLine(data []byte) (first string, rest []byte) {
	i := indexByte(data, '\n')
	if i < 0 {
		return string(data), nil
	}
	return string(data[:i]), data[i+1:]
}

func indexByte(data []byte, b byte) int {
	for i, c := range data {
		if c == b {
			return i
		}
	}
	return -1
}

// uniqueSaveName appends _1, _2, ... before the extension until the name
// is free, matching unique_save_name.
func uniqueSaveName(base string) string {
	if !fileExists(base) {
		return base
	}
	name, ext := base, ""
	if i := strings.LastIndex(base, "."); i > 0 {
		name, ext = base[:i], base[i+1:]
	}
	for i := 1; ; i++ {
		var candidate string
		if ext != "" {
			candidate = fmt.Sprintf("%s_%d.%s", name, i, ext)
		} else {
			candidate = fmt.Sprintf("%s_%d", name, i)
		}
		if !fileExists(candidate) {
			return candidate
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
