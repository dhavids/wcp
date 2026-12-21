package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/clipboard"
	"wcp/utils/config"
)

// uploadConfig is the per-run encryption and storage configuration,
// resolved once from flags, the stored key and env vars.
type uploadConfig struct {
	storedKey string
	encrypt   bool
	// wcpMode is "temp", "permanent", "web", "once" or "buffer".
	wcpMode string
	// name is the uploaded file's name, "" for text
	name string
}

// resolveUploadConfig validates flag combinations, picks the storage mode
// and decides whether this upload is encrypted: -u (plain) wins, then -e,
// otherwise everything is encrypted.
func resolveUploadConfig(f *Flags) (uploadConfig, error) {
	if f.KeyLen < 12 || f.KeyLen > 64 {
		return uploadConfig{}, fmt.Errorf(
			"--key-len must be a whole number from 12 to 64 (default 12)",
		)
	}

	wcpMode := "temp"
	if f.Permanent && f.Share {
		return uploadConfig{}, fmt.Errorf("-p and -w can't be combined")
	}
	if f.Permanent {
		wcpMode = "permanent"
	}
	// A share is fetched by others, who never hold the stored key
	if f.Share {
		wcpMode = "web"
		f.NoStoredKey = true
	}
	if f.Once {
		wcpMode = "once"
	}

	storedKey := ""
	if !f.NoStoredKey {
		var err error
		storedKey, err = config.ReadStoredKey()
		if err != nil {
			return uploadConfig{}, err
		}
	}

	return uploadConfig{
		storedKey: storedKey,
		encrypt:   !f.Plain,
		wcpMode:   wcpMode,
	}, nil
}

// uploadText uploads plain text (used by the text-argument path, stdin,
// -c/--clipboard, and -s/--send) and returns the string to print — the short
// code, or a CODE-KEY pair when no key is stored.
func uploadText(f *Flags, text string, _ string) (string, int) {
	return runUpload(f, strings.NewReader(text), "paste.txt", "")
}

// uploadFile uploads a real file from disk, applying the encrypted-size
// ceiling (MAX_ENC_SIZE, raised to MAX_FORCE_SIZE by -f) and prefixing
// the wcp-name header so retrieval restores the original filename.
func uploadFile(f *Flags, path string) int {
	info, err := os.Stat(path)
	if err != nil {
		printError(err.Error())
		return 1
	}

	cfg, err := resolveUploadConfig(f)
	if err != nil {
		printError(err.Error())
		return 1
	}

	size := info.Size()
	if cfg.encrypt && size > maxEncSize && !f.Force {
		printError(fmt.Sprintf(
			"%s is over the %s encrypted limit — pass -f to raise it to %s, "+
				"or -u to upload it unencrypted",
			humanSize(int(size)), humanSize(maxEncSize), humanSize(maxForceSize)))
		return 1
	}
	if cfg.encrypt && size > maxForceSize {
		printError(fmt.Sprintf("-f cannot encrypt it - %s is over the %s encrypted limit",
			humanSize(int(size)), humanSize(maxForceSize)))
		return 1
	}

	file, err := os.Open(path)
	if err != nil {
		printError(err.Error())
		return 1
	}
	defer file.Close()

	name := filepath.Base(path)
	emitted, exitCode := runUploadWithConfig(f, cfg, file, name, name)
	if exitCode != 0 {
		return exitCode
	}
	printInfo(emitted)
	return 0
}

// uploadBytes uploads data as a file called name, holding it to the
// same size limits as a file on disk.
func uploadBytes(f *Flags, data []byte, name string) int {
	cfg, err := resolveUploadConfig(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	size := len(data)
	if cfg.encrypt && size > maxEncSize && !f.Force {
		printError(fmt.Sprintf(
			"%s is %s, over the %s encrypted limit — pass -f to raise it to %s, "+
				"or -u to upload it unencrypted",
			name, humanSize(size), humanSize(maxEncSize), humanSize(maxForceSize)))
		return 1
	}
	if cfg.encrypt && size > maxForceSize {
		printError(fmt.Sprintf("-f cannot encrypt it - %s is over the %s encrypted limit",
			humanSize(size), humanSize(maxForceSize)))
		return 1
	}
	emitted, exitCode := runUploadWithConfig(f, cfg, bytes.NewReader(data), name, name)
	if exitCode != 0 {
		return exitCode
	}
	printInfo(emitted)
	return 0
}

// uploadStdin uploads raw stdin bytes (no wcp-name header, matching the
// bash stdin path).
func uploadStdin(f *Flags, data io.Reader) int {
	emitted, exitCode := runUpload(f, data, "stdin.txt", "")
	if exitCode != 0 {
		return exitCode
	}
	printInfo(emitted)
	return 0
}

// pushClipboardToWcpHostBuffer reads the local clipboard and uploads
// it to the configured wcp-host server's single buffer slot — wcpc's
// behavior. Reuses the normal encrypt/key pipeline, only overriding the
// mode to always be the buffer, regardless of -p/-w.
func pushClipboardToWcpHostBuffer(f *Flags) int {
	text, err := clipboard.Paste()
	if err != nil || text == "" {
		// No text: a screenshot or copied picture goes up as a PNG file
		image, imageErr := clipboard.PasteImage()
		if len(image) > maxForceSize {
			printError("wcpc: the clipboard image is over " + humanSize(maxForceSize))
			return 1
		}
		if len(image) > 0 {
			return pushToBuffer(f, bytes.NewReader(image), "clipboard.png", "clipboard.png")
		}
		if err != nil || errors.Is(imageErr, clipboard.ErrNoTool) {
			printError("wcpc could not read the clipboard; " + clipboard.Hint())
			return 1
		}
		printError("wcpc: the clipboard holds no text or image")
		return 1
	}

	if candidate := strings.TrimSpace(text); isUploadableFile(candidate) {
		return pushFileToBuffer(f, candidate)
	}
	return pushToBuffer(f, strings.NewReader(text), "paste.txt", "")
}

// pushFileToBuffer puts the file at path in the buffer, so wcpp and wcpv
// on another machine save it as that file.
// Buffer pushes skip the -f limit for encrypted files: the 30s buffer
// limit already stops anything too large to arrive quickly.
func pushFileToBuffer(f *Flags, path string) int {
	if info, err := os.Stat(path); err == nil && info.Size() > maxForceSize {
		printError(fmt.Sprintf("wcpc: %s is over %s", path, humanSize(maxForceSize)))
		return 1
	}
	file, err := os.Open(path)
	if err != nil {
		printError(err.Error())
		return 1
	}
	defer file.Close()
	name := filepath.Base(path)
	return pushToBuffer(f, file, name, name)
}

// pushToBuffer uploads data to the wcp-host buffer under name; fileName
// is "" for text, which arrives as text rather than a file.
func pushToBuffer(f *Flags, data io.Reader, name, fileName string) int {
	cfg, err := resolveUploadConfig(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	cfg.wcpMode = "buffer"
	// A buffer push prints no code, so a throwaway key would be lost
	if cfg.encrypt && cfg.storedKey == "" {
		printError("wcpc needs a stored key, shared by every machine that reads " +
			"the buffer — run wcp set key (or pass -u to push it unencrypted)")
		return 1
	}

	if _, exitCode := runUploadWithConfig(f, cfg, data, name, fileName); exitCode != 0 {
		return exitCode
	}
	printInfo("pushed to buffer")
	return 0
}

// Helpers

func runUpload(f *Flags, data io.Reader, uploadFilename, wcpName string) (string, int) {
	cfg, err := resolveUploadConfig(f)
	if err != nil {
		printError(err.Error())
		return "", 1
	}
	return runUploadWithConfig(f, cfg, data, uploadFilename, wcpName)
}

func runUploadWithConfig(
	f *Flags, cfg uploadConfig, data io.Reader, uploadFilename, wcpName string,
) (string, int) {
	raw, err := io.ReadAll(data)
	if err != nil {
		printError(err.Error())
		return "", 1
	}

	key := cfg.storedKey
	emitKey := ""
	body := raw
	if cfg.encrypt {
		// Only an encrypted upload needs its filename smuggled inside
		// the plaintext (as a wcp-name header) — the server can't see
		// it otherwise. A plain upload keeps its real multipart
		// filename and Content-Type, so retrieval doesn't need this.
		plaintext := raw
		if wcpName != "" {
			plaintext = append([]byte("wcp-name:"+wcpName+"\n"), raw...)
		}
		if key == "" {
			key, err = config.GenKey(f.KeyLen)
			if err != nil {
				printError(err.Error())
				return "", 1
			}
			emitKey = key
		}
		encoded, err := cipher.Encrypt(plaintext, key)
		if err != nil {
			printError(err.Error())
			return "", 1
		}
		body = []byte(encoded)
	}

	// An encrypted upload's name travels only in its encrypted label
	cfg.name = wcpName
	label := ""
	if cfg.encrypt {
		uploadFilename, label = "", sealLabel(raw, wcpName)
	}

	limit := backend.UploadMaxTime
	if cfg.wcpMode == "buffer" {
		limit = backend.BufferMaxTime
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return uploadToWcpHost(f, cfg, ctx, body, uploadFilename, label, emitKey)
}

// uploadToWcpHost sends body to the configured wcp-host server under
// cfg.wcpMode, needing a stored username — there's no anonymous upload.
func uploadToWcpHost(
	f *Flags, cfg uploadConfig, ctx context.Context, body []byte,
	uploadFilename, label, emitKey string,
) (string, int) {
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return "", 1
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return "", 1
	}
	if tailnet, public := onPublicRoute(host); public && len(body) > publicUploadLimit {
		printError("Uploads over about 75 MB need the tailnet, and " + tailnet +
			" can't be reached from here. Connect to the tailnet and try again.")
		return "", 1
	}

	assigned, err := backend.UploadWcpHost(
		ctx, host, user, token, cfg.wcpMode, uploadFilename, label,
		bytes.NewReader(body),
	)
	down := errors.Is(err, backend.ErrUnreachable) || errors.Is(err, backend.ErrNoServer)
	if down && cfg.wcpMode != "buffer" {
		stored, _ := storedWcpHost(f)
		return queueFailedUpload(f, cfg, stored, user, body, uploadFilename, label, emitKey)
	}
	if err != nil && cfg.wcpMode == "buffer" && ctx.Err() == context.DeadlineExceeded {
		printError(fmt.Sprintf("the buffer push gave up after %s — too large for "+
			"the buffer; upload it as a file or with wcp instead",
			backend.BufferMaxTime))
		return "", 1
	}
	if err != nil {
		printError(err.Error())
		return "", 1
	}

	// A buffer push has no code worth printing or copying — doing so
	// would immediately clobber the very clipboard content wcpc just
	// read, with the "code" string. The caller prints its own
	// confirmation instead.
	if cfg.wcpMode == "buffer" {
		return "", 0
	}

	// Codes and links go to others, who use the public address
	shown := publicWcpHost(f)
	out := emitWcpHostResult(f, shown, user, assigned, emitKey)
	share := cfg.wcpMode == "web" || cfg.wcpMode == "once"
	if share && emitKey != "" && !f.Link {
		printInfo("browser link: " + shareLink(shown, user, assigned, emitKey))
	}
	return out, 0
}

// queueFailedUpload keeps an upload whose server can't be reached, to
// go out by itself later, and says so in place of a code.
func queueFailedUpload(
	f *Flags, cfg uploadConfig, host, user string, body []byte,
	uploadFilename, label, emitKey string,
) (string, int) {
	name := cfg.name
	if name == "" {
		name = "text"
	}
	q := queuedUpload{
		Host: host, User: user, Mode: cfg.wcpMode, Filename: uploadFilename,
		Label: label, Name: name, EmitKey: emitKey, Link: f.Link,
	}
	if err := enqueueUpload(q, body); err != nil {
		printError("the server can't be reached, and queueing failed: " + err.Error())
		return "", 1
	}
	printWarn(fmt.Sprintf("%s can't be reached. Queued; it will be sent later.",
		shortName(host)))
	return "", 0
}

// emitWcpHostResult builds the printed line for a wcp-host upload.
// The printed code is always "<user>/<code>" (not a bare code) so
// whoever it's handed to — on the CLI or the web page — can retrieve
// it without first having to know whose account it landed in.
func emitWcpHostResult(f *Flags, host, user, assignedCode, key string) string {
	addressed := user + "/" + assignedCode

	var out string
	switch {
	case f.Link && key != "" && strings.HasPrefix(assignedCode, "s"):
		out = shareLink(host, user, assignedCode, key)
	case f.Link:
		out = strings.TrimSuffix(host, "/") + "/" + addressed
	default:
		out = addressed
	}
	if key != "" && !strings.Contains(out, "#") {
		out += "-" + key
	}
	maybeCopy(f, out)
	// The server's name is printed, never copied with the code
	if f.Host == "" && config.ServerTagDue() {
		out += " @" + activeServerName()
	}
	return out
}

// shareLink is the browser link for a share: the key goes after "#",
// which browsers never send to the server.
func shareLink(host, user, code, key string) string {
	return strings.TrimSuffix(host, "/") + "/" + user + "/" + code + "#" + key
}

// maybeCopy copies by default on a terminal; --copy forces it even when
// redirected, -n/WCP_NO_COPY disables it entirely.
func maybeCopy(f *Flags, text string) {
	if f.NoCopy {
		return
	}
	if !f.Copy && !isTerminal(os.Stdout) {
		return
	}
	if err := clipboard.Copy(text); err != nil && f.Copy {
		printWarn("--copy could not reach the clipboard; " + clipboard.Hint())
	}
}

const (
	maxEncSize   = 1048576
	maxForceSize = 104857600
	// maxCodeToClipboard caps what -x puts on the clipboard from a code
	maxCodeToClipboard = 10485760
)
