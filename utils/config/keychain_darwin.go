package config

import (
	"os/exec"
	"strings"
)

// The macOS Keychain holds the file key as a generic password.

func keychainGet() (string, error) {
	out, err := exec.Command("security", "find-generic-password",
		"-s", "wcp", "-a", "file-key", "-w").Output()
	return strings.TrimSpace(string(out)), err
}

func keychainPut(value string) error {
	return exec.Command("security", "add-generic-password", "-U",
		"-s", "wcp", "-a", "file-key", "-l", "wcp file key", "-w", value).Run()
}
