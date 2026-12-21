//go:build !windows && !darwin

package config

import (
	"errors"
	"os/exec"
	"strings"
)

// Linux and the BSDs reach the desktop keyring (GNOME Keyring, KWallet)
// through the Secret Service, via libsecret's secret-tool.

func keychainGet() (string, error) {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return "", errNoSecretTool
	}
	out, err := exec.Command("secret-tool", "lookup",
		"service", "wcp", "account", "file-key").Output()
	return strings.TrimSpace(string(out)), err
}

func keychainPut(value string) error {
	if _, err := exec.LookPath("secret-tool"); err != nil {
		return errNoSecretTool
	}
	cmd := exec.Command("secret-tool", "store", "--label", "wcp file key",
		"service", "wcp", "account", "file-key")
	cmd.Stdin = strings.NewReader(value)
	if out, err := cmd.CombinedOutput(); err != nil {
		return errors.New("secret-tool: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// Helpers

var errNoSecretTool = errors.New(
	"secret-tool not found; install libsecret-tools (Debian/Ubuntu) or " +
		"libsecret (Fedora, Arch), with a desktop keyring running",
)
