package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// sealedPrefix marks a secret file sealed by the OS keychain; the rest
// of the line is the sealed bytes in base64.
const sealedPrefix = "wcp-sealed:1:"

// errKeychainLocked explains a sealed file this session can't open.
var errKeychainLocked = errors.New(
	"the keychain did not open (locked, or a session such as SSH that " +
		"can't reach it); use wcp from your desktop session, or run " +
		"wcp set keychain off there",
)

// Public functions

// KeychainOn reports whether secrets are sealed by the OS keychain.
func KeychainOn() bool {
	_, err := os.Stat(keychainMarkerPath())
	return err == nil
}

// SetKeychain seals every stored token and key with the OS keychain,
// or turns them back into plain 0600 files when on is false.
func SetKeychain(on bool) error {
	if on {
		if err := keychainReady(); err != nil {
			return fmt.Errorf("config: the keychain can't be used here: %w", err)
		}
	}
	for _, path := range secretPaths() {
		value, err := readSecret(path)
		if err != nil {
			return err
		}
		if value == "" {
			continue
		}
		if err := storeSecret(path, value, on); err != nil {
			return err
		}
	}
	if !on {
		err := os.Remove(keychainMarkerPath())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("config: %w", err)
		}
		return nil
	}
	return os.WriteFile(keychainMarkerPath(), []byte("on\n"), 0o600)
}

// Helpers

func keychainMarkerPath() string {
	return filepath.Join(xdgConfigHome(), "wcp", "keychain")
}

// secretPaths lists the token and key files of the active login and
// of every saved server.
func secretPaths() []string {
	paths := []string{TokenPath(), KeyPath()}
	entries, _ := os.ReadDir(ProfilesDir())
	for _, e := range entries {
		if e.IsDir() {
			dir := filepath.Join(ProfilesDir(), e.Name())
			paths = append(paths,
				filepath.Join(dir, "token"), filepath.Join(dir, "key"))
		}
	}
	return paths
}

// readSecret returns a token or key file's value, opening it with the
// keychain when it is sealed; a missing file is "".
func readSecret(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("config: reading %s: %w", filepath.Base(path), err)
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, sealedPrefix) {
		return line, nil
	}
	sealed, err := base64.StdEncoding.DecodeString(
		strings.TrimPrefix(line, sealedPrefix))
	if err != nil {
		return "", fmt.Errorf("config: %s is damaged", filepath.Base(path))
	}
	plain, err := keychainOpen(sealed)
	if err != nil {
		return "", fmt.Errorf("config: reading %s: %w", filepath.Base(path),
			errKeychainLocked)
	}
	return string(plain), nil
}

// writeSecret stores a token or key, sealed when the keychain is on.
func writeSecret(path, value string) error {
	return storeSecret(path, value, KeychainOn())
}

func storeSecret(path, value string, seal bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	line := value
	if seal {
		sealed, err := keychainSeal([]byte(value))
		if err != nil {
			return fmt.Errorf("config: sealing %s: %w", filepath.Base(path), err)
		}
		line = sealedPrefix + base64.StdEncoding.EncodeToString(sealed)
	}
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		return fmt.Errorf("config: writing %s: %w", filepath.Base(path), err)
	}
	return nil
}
