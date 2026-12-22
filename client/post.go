package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/nacl/box"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/config"
)

const (
	postUsage  = "usage: wcp post <user> <file | code | text...> (-f: the text as is)"
	inboxUsage = "usage: wcp list inbox | wcp open inbox <n> [-u] | " +
		"wcp keep inbox <n> [-p] | wcp rm inbox <n>..."
)

// runPost handles `wcp post <user> <file | text...>`: seals a file,
// text or piped input to another user on the same server, for their
// wcp inbox. Only that user's devices can open it.
func runPost(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printError(postUsage)
		return 2
	}
	to, rest := args[0], args[1:]
	if len(rest) > 0 && (rest[0] == "-f" || rest[0] == "--force") {
		rest = append([]string{"--"}, rest[1:]...)
	}
	host, user, token, ok := postLogin()
	if !ok {
		return 1
	}

	plain, fileName, err := postContent(rest)
	if err != nil {
		printError(err.Error())
		return 1
	}
	// One word shaped like a code posts that code's content; -f posts the word
	if len(rest) == 1 && rest[0] != "--" && fileName == "" &&
		looksLikeWcpHostTarget(rest[0]) {
		bare, err := ownCodes(rest, user)
		if err != nil {
			printError(err.Error())
			return 1
		}
		if plain, fileName, ok = openOwnCode(host, user, token, bare[0]); !ok {
			return 1
		}
	}
	if len(plain) > maxFileSize {
		printError("that is over " + humanSize(maxFileSize) + ", the most wcp post sends")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.UploadMaxTime)
	defer cancel()
	keys, err := backend.GetPostKeys(ctx, host, user, token, to)
	if errors.Is(err, backend.ErrNotFound) {
		printError(fmt.Sprintf("%s has no inbox yet. Ask them to run wcp list inbox once.", to))
		return 1
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	public, err := decodeKey(keys.Public)
	if err != nil {
		printError(fmt.Sprintf("%s's inbox key is not valid", to))
		return 1
	}

	body := plain
	if fileName != "" {
		body = append([]byte("wcp-name:"+fileName+"\n"), plain...)
	}
	sealed, err := box.SealAnonymous(nil, body, public, rand.Reader)
	if err != nil {
		printError(err.Error())
		return 1
	}
	labelPlain := []byte(labelText(plain, fileName))
	label, err := box.SealAnonymous(nil, labelPlain, public, rand.Reader)
	if err != nil {
		printError(err.Error())
		return 1
	}

	if _, err := backend.PostWcpHost(ctx, host, user, token, to,
		base64.StdEncoding.EncodeToString(label), sealed); err != nil {
		printError(err.Error())
		return 1
	}
	what := "text"
	if fileName != "" {
		what = fileName
	}
	printInfo(fmt.Sprintf("Sent %s to %s's inbox.", what, to))
	return 0
}

// runInbox handles `wcp inbox [<n> | rm <n>...]`: lists what others
// posted to this user, opens item n (saving a file, printing text), or
// deletes items. The first run sets up the user's inbox keys.
func runInbox(args []string) int {
	host, user, token, ok := postLogin()
	if !ok {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), backend.DownloadMaxTime)
	defer cancel()
	public, private, err := inboxKeys(ctx, host, user, token)
	if err != nil {
		printError(err.Error())
		return 1
	}

	switch {
	case len(args) == 0:
		rc := listInbox(ctx, host, user, token, public, private)
		if rc == 0 {
			markInboxListed()
		}
		return rc
	case isNumber(args[0]):
		f, err := ParseArgs(args[1:])
		if err != nil {
			printError(err.Error())
			return 1
		}
		if len(f.Args) > 0 {
			printError("usage: wcp open inbox <n> [-u] [-o <path>]")
			return 1
		}
		return openInboxItem(ctx, host, user, token, args[0], f, public, private)
	case len(args) == 2 && args[0] == "keep",
		len(args) == 3 && args[0] == "keep" && args[2] == "-p":
		return keepInboxItem(ctx, host, user, token, args[1], len(args) == 3, public, private)
	case len(args) > 1 && args[0] == "rm":
		failed := 0
		for _, id := range args[1:] {
			err := backend.DeleteWcpHost(ctx, host, user, token, "inbox/"+id)
			if err != nil {
				printError(fmt.Sprintf("Inbox item %s: %v", id, err))
				failed++
				continue
			}
			printInfo("Deleted inbox item " + id + ".")
		}
		if failed > 0 {
			return 1
		}
		return 0
	}
	printError(inboxUsage)
	return 2
}

// Helpers

// postLogin returns the active login, which post and inbox need with
// its stored key.
func postLogin() (host, user, token string, ok bool) {
	host, err := resolveWcpHost(&Flags{})
	if err != nil {
		printError("Not signed in to a server. Run wcp join <line> first.")
		return "", "", "", false
	}
	user, token, err = requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return "", "", "", false
	}
	return host, user, token, true
}

// postContent reads what to post: a file, text arguments, or stdin.
func postContent(args []string) (data []byte, fileName string, err error) {
	literal := len(args) > 0 && args[0] == "--"
	if literal {
		args = args[1:]
	}
	if len(args) == 1 && !literal && isUploadableFile(args[0]) {
		data, err = os.ReadFile(args[0])
		return data, filepath.Base(args[0]), err
	}
	if len(args) > 0 {
		return []byte(strings.Join(args, " ")), "", nil
	}
	if isTerminal(os.Stdin) {
		return nil, "", errors.New(postUsage)
	}
	data, err = readAllStdin()
	return data, "", err
}

// inboxKeys returns user's inbox key pair, opening the private key with
// the stored key, or creates and saves the pair on first use.
func inboxKeys(
	ctx context.Context, host, user, token string,
) (public, private *[32]byte, err error) {
	stored, err := config.ReadStoredKey()
	if err != nil {
		return nil, nil, err
	}
	if stored == "" {
		return nil, nil, errors.New("the inbox needs your key - wcp get key on " +
			"another device, then wcp set key <key> here")
	}

	keys, err := backend.GetPostKeys(ctx, host, user, token, user)
	if errors.Is(err, backend.ErrNotFound) {
		if keys, err = createInboxKeys(ctx, host, user, token, stored); err != nil {
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	}

	public, err = decodeKey(keys.Public)
	if err != nil {
		return nil, nil, errors.New("this user's inbox key on the server is not valid")
	}
	opened, err := cipher.Decrypt(keys.SealedPrivate, stored)
	if err != nil {
		return nil, nil, errors.New("this device's stored key does not open the " +
			"inbox key - it differs from your other devices' key")
	}
	private, err = decodeKey(string(opened))
	if err != nil {
		return nil, nil, errors.New("the inbox key on the server is not valid")
	}
	return public, private, nil
}

// createInboxKeys makes user's key pair and saves it on the server,
// taking the pair another device saved first if it raced this one.
func createInboxKeys(
	ctx context.Context, host, user, token, stored string,
) (backend.PostKeys, error) {
	public, private, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return backend.PostKeys{}, err
	}
	privateText := base64.StdEncoding.EncodeToString(private[:])
	sealed, err := cipher.Encrypt([]byte(privateText), stored)
	if err != nil {
		return backend.PostKeys{}, err
	}
	keys := backend.PostKeys{
		Public: base64.StdEncoding.EncodeToString(public[:]), SealedPrivate: sealed,
	}
	err = backend.SetPostKeys(ctx, host, user, token, keys)
	if errors.Is(err, backend.ErrKeysExist) {
		return backend.GetPostKeys(ctx, host, user, token, user)
	}
	if err != nil {
		return backend.PostKeys{}, err
	}
	printInfo("Your inbox is set up.")
	return keys, nil
}

func listInbox(
	ctx context.Context, host, user, token string, public, private *[32]byte,
) int {
	rows, err := backend.ListInbox(ctx, host, user, token)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(rows) == 0 {
		printInfo("Your inbox is empty.")
		return 0
	}
	for _, row := range rows {
		name, size := "(unreadable)", row.Size
		sealed, err := base64.StdEncoding.DecodeString(row.Label)
		if plain, ok := box.OpenAnonymous(nil, sealed, public, private); err == nil && ok {
			name, size = parseLabel(plain, row.Size)
		}
		fmt.Printf("  %-4s from %-10s %s  %7s  %s\n", row.ID, row.From, fitName(name),
			humanSize(int(size)), row.SentAt.Local().Format("2006-01-02 15:04"))
	}
	return 0
}

func openInboxItem(
	ctx context.Context, host, user, token, id string, f *Flags,
	public, private *[32]byte,
) int {
	sealed, err := backend.GetInboxItem(ctx, host, user, token, id)
	if errors.Is(err, backend.ErrNotFound) {
		printError("There is no inbox item " + id + ". wcp list inbox lists them.")
		return 1
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	plain, ok := box.OpenAnonymous(nil, sealed, public, private)
	if !ok {
		printError("Inbox item " + id + " can't be opened with your inbox key.")
		return 1
	}
	if f.OutFile == "" && f.DownloadDir == "" &&
		bytes.HasPrefix(plain, []byte("wcp-name:")) {
		f.DownloadDir = filepath.Join(downloadDir(), "inbox") + string(filepath.Separator)
	}
	return emitPlaintext(f, plain, "", stdoutSink)
}

// keepInboxItem moves an inbox item to a temporary or permanent code:
// it opens the item here, uploads it like any other upload, and only
// then removes it from the inbox.
func keepInboxItem(
	ctx context.Context, host, user, token, id string, permanent bool,
	public, private *[32]byte,
) int {
	sealed, err := backend.GetInboxItem(ctx, host, user, token, id)
	if errors.Is(err, backend.ErrNotFound) {
		printError("There is no inbox item " + id + ". wcp list inbox lists them.")
		return 1
	}
	if err != nil {
		printError(err.Error())
		return 1
	}
	plain, ok := box.OpenAnonymous(nil, sealed, public, private)
	if !ok {
		printError("Inbox item " + id + " can't be opened with your inbox key.")
		return 1
	}
	name := ""
	if first, rest, found := bytes.Cut(plain, []byte("\n")); found &&
		bytes.HasPrefix(first, []byte("wcp-name:")) {
		plain, name = rest, strings.TrimPrefix(string(first), "wcp-name:")
	}

	f, err := ParseArgs(nil)
	if err != nil {
		printError(err.Error())
		return 1
	}
	f.Permanent = permanent
	code, exit := runUpload(f, bytes.NewReader(plain), name, name)
	if exit != 0 || code == "" {
		printError("Inbox item " + id + " stays in your inbox.")
		return 1
	}
	if err := backend.DeleteWcpHost(ctx, host, user, token, "inbox/"+id); err != nil {
		printWarn("Kept it, but could not remove inbox item " + id + ": " + err.Error())
		return 1
	}
	printInfo("Kept inbox item " + id + " as " + code + ".")
	return 0
}

// decodeKey reads a base64 32-byte box key.
func decodeKey(text string) (*[32]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(raw) != 32 {
		return nil, errors.New("not a 32-byte key")
	}
	var key [32]byte
	copy(key[:], raw)
	return &key, nil
}
