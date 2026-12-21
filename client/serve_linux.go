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
// `wcp serve`, restarted if it fails, and turns on lingering where this
// user may, so the unit starts at boot rather than at login.
func installServeAutostart(execPath string, args []string, _ string) error {
	exec.Command("loginctl", "enable-linger").Run()
	dir, err := systemdUserDir()
	if err != nil {
		return fmt.Errorf("finding the systemd user folder: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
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
		return fmt.Errorf("writing %s: %w", path, err)
	}

	if err := systemctlUser("daemon-reload"); err != nil {
		// su and some SSH setups leave no systemd user session to talk to
		if strings.Contains(err.Error(), "bus") {
			return fmt.Errorf("there is no systemd user session for %s — log in "+
				"directly (SSH or the desktop, not su), or have an admin run "+
				"sudo loginctl enable-linger %s, then try again",
				os.Getenv("USER"), os.Getenv("USER"))
		}
		return fmt.Errorf("loading the unit: %w", err)
	}
	if err := systemctlUser("enable", "--now", serveUnitName); err != nil {
		return fmt.Errorf("starting the unit: %w", err)
	}
	return nil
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

// restartServeAutostart restarts the installed server so it runs an
// updated binary; restarted is false when none is installed and running.
func restartServeAutostart() (restarted bool, err error) {
	if exec.Command("systemctl", "--user", "is-active", "--quiet", serveUnitName).
		Run() != nil {
		return false, nil
	}
	return true, systemctlUser("restart", serveUnitName)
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

// serveAutostartNote gives the admin step that lets the server start at
// boot, when lingering is still off for this user.
func serveAutostartNote() string {
	user := os.Getenv("USER")
	out, err := exec.Command("loginctl", "show-user", user, "--property=Linger").Output()
	if err != nil || strings.TrimSpace(string(out)) != "Linger=no" {
		return ""
	}
	why := "this system's rules don't let you allow it yourself"
	if exec.Command("systemctl", "is-active", "--quiet", "polkit").Run() != nil {
		why = "this system has no polkit, which would let you allow it yourself"
	}
	return "it starts when you log in, not at boot, until an admin runs this " +
		"once (" + why + "): sudo loginctl enable-linger " + user
}
