//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const serveUnitName = "wcp-serve.service"

// installServeAutostart writes and starts a systemd user unit for
// `wcp serve`; systemd restarts it if it stops.
func installServeAutostart(execPath string, args []string, _ string) error {
	dir, err := systemdUserDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	words := []string{strconv.Quote(execPath)}
	words = append(words, args...)
	unit := fmt.Sprintf(`[Unit]
Description=wcp server (wcp serve)

[Service]
ExecStart=%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, strings.Join(words, " "))
	path := filepath.Join(dir, serveUnitName)
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return err
	}

	if err := systemctlUser("daemon-reload"); err != nil {
		return err
	}
	return systemctlUser("enable", "--now", serveUnitName)
}

// removeServeAutostart stops and deletes the systemd user unit.
func removeServeAutostart(_ string) error {
	// Ignore "not loaded" — removing something already gone is fine
	exec.Command("systemctl", "--user", "disable", "--now", serveUnitName).Run()

	dir, err := systemdUserDir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, serveUnitName)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return exec.Command("systemctl", "--user", "daemon-reload").Run()
}

// systemctlUser runs `systemctl --user args...`, returning its output as
// the error when it fails.
func systemctlUser(args ...string) error {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).
		CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %s",
			strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

// serveAutostartNote explains how to start the server at boot rather
// than at login, when lingering is off for this user.
func serveAutostartNote() string {
	user := os.Getenv("USER")
	out, err := exec.Command("loginctl", "show-user", user, "--property=Linger").Output()
	if err != nil || strings.TrimSpace(string(out)) != "Linger=no" {
		return ""
	}
	return "it runs while you are logged in; to start it at boot instead, run: " +
		"sudo loginctl enable-linger " + user
}
