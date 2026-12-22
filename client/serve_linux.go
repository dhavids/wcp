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

// serveRunner is how wcp setup server -d starts the server here.
const serveRunner = runnerUser

// serveConfPath is where wcp setup server -d keeps its server.json.
func serveConfPath() (string, error) {
	dir, err := hostDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(dir), "server.json"), nil
}

// serveCopyPath is where wcp setup server -d keeps the server's own copy
// of wcp.
func serveCopyPath() (string, error) {
	dir, err := hostDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(dir), "server", "wcp"), nil
}

// oldServeServer reads a wcp setup server -d from before server.json
// from its systemd user unit.
func oldServeServer(conf string) (serverInstall, bool) {
	dir, err := systemdUserDir()
	if err != nil {
		return serverInstall{}, false
	}
	words := unitExecStart(filepath.Join(dir, serveUnitName))
	if len(words) == 0 {
		return serverInstall{}, false
	}
	s := serverInstall{Runner: runnerUser, conf: conf, old: true}
	s.Exe, s.DataDir, s.Addr, s.Tailnet = readServeArgs(words)
	return s, true
}

// controlServe starts, stops or restarts the systemd user unit.
func controlServe(action string) error {
	return systemctlUser(action, serveUnitName)
}

// pointServe makes the systemd user unit run target, and returns how to
// undo it.
func pointServe(target string) (func(), error) {
	dir, err := systemdUserDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, serveUnitName)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	next, err := pointUnit(string(raw), target)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return nil, err
	}
	undo := func() {
		os.WriteFile(path, raw, 0o644)
		systemctlUser("daemon-reload")
	}
	if err := systemctlUser("daemon-reload"); err != nil {
		undo()
		return nil, err
	}
	return undo, nil
}
