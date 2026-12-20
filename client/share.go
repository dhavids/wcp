package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/cipher"
	"wcp/utils/config"
)

// shareUsage is share's usage line.
const shareUsage = "usage: wcp share <code> (one of your temp or p codes)"

// runShare handles `wcp share <code>`: fetches one of the user's own
// entries, opens it with the stored key and uploads it again as a share
// under a new one-time key, printing its code-key and browser link.
func runShare(args []string) int {
	if len(args) != 1 || args[0] == "-h" || args[0] == "--help" {
		printError(shareUsage)
		return 2
	}
	user, token, err := requireStoredLogin()
	if err != nil {
		printError(err.Error())
		return 1
	}
	bare, err := ownCodes(args, user)
	if err != nil {
		printError(err.Error())
		return 1
	}
	f, err := ParseArgs([]string{"-w"})
	if err != nil {
		printError(err.Error())
		return 1
	}
	host, err := resolveWcpHost(f)
	if err != nil {
		printError(err.Error())
		return 1
	}

	plain, name, ok := openOwnCode(host, user, token, bare[0])
	if !ok {
		return 1
	}
	uploadName := "paste.txt"
	if name != "" {
		uploadName = name
	}

	cfg, err := resolveUploadConfig(f)
	if err != nil {
		printError(err.Error())
		return 1
	}
	out, exitCode := runUploadWithConfig(f, cfg, bytes.NewReader(plain), uploadName, name)
	if exitCode != 0 {
		return exitCode
	}
	printInfo(out)
	printInfo("Anyone with this code and key can open it for 24 hours.")
	return 0
}

// openOwnCode fetches one of the user's own codes and opens it with the
// stored key, returning the content and its file name ("" for text).
// It prints why when it fails.
func openOwnCode(host, user, token, c string) (plain []byte, name string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), backend.DownloadMaxTime)
	defer cancel()
	body, err := backend.RetrieveWcpHost(ctx, host, user, token, c)
	if errors.Is(err, backend.ErrNotFound) {
		printMiss(fmt.Sprintf("%q", c))
		return nil, "", false
	}
	if err != nil {
		printError(err.Error())
		return nil, "", false
	}

	plain = body
	if sealed := strings.TrimSpace(string(body)); strings.HasPrefix(sealed, "U2FsdGVkX1") {
		key, _ := config.ReadStoredKey()
		if plain, err = cipher.Decrypt(sealed, key); err != nil {
			printError("Your stored key does not open " + c + ".")
			return nil, "", false
		}
	}

	// A file carries its name as a first line
	if first, rest, found := bytes.Cut(plain, []byte("\n")); found &&
		bytes.HasPrefix(first, []byte("wcp-name:")) {
		return rest, strings.TrimPrefix(string(first), "wcp-name:"), true
	}
	return plain, "", true
}
