//go:build darwin

package main

import (
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	serveAgentLabel = "wcp.serve"
	serveDaemonPath = "/Library/LaunchDaemons/" + serveAgentLabel + ".plist"
)

// installServeAutostart writes and loads a LaunchDaemon that runs `wcp
// serve` as the sudo user from boot, restarted if it fails, and drops
// the LaunchAgent older installs used. It needs sudo.
func installServeAutostart(execPath string, args []string, dataDir string) error {
	name := os.Getenv("SUDO_USER")
	if os.Geteuid() != 0 || name == "" {
		return errors.New("this needs sudo, since the server starts with the " +
			`Mac: sudo "$(command -v wcp)" serve --install`)
	}
	owner, err := user.Lookup(name)
	if err != nil {
		return fmt.Errorf("looking up %s: %w", name, err)
	}
	uid, _ := strconv.Atoi(owner.Uid)
	gid, _ := strconv.Atoi(owner.Gid)

	// The data folder must stay the user's, though root creates it
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dataDir, err)
	}
	for _, dir := range []string{filepath.Dir(dataDir), dataDir} {
		if err := os.Chown(dir, uid, gid); err != nil {
			return fmt.Errorf("handing %s to %s: %w", dir, name, err)
		}
	}

	agent, err := serveAgentPath()
	if err != nil {
		return err
	}
	exec.Command("launchctl", "bootout", "gui/"+owner.Uid+"/"+serveAgentLabel).Run()
	if err := os.Remove(agent); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", agent, err)
	}

	plist := renderServePlist(execPath, args, dataDir, owner.Username)
	if err := os.WriteFile(serveDaemonPath, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", serveDaemonPath, err)
	}
	return launchctlLoad(serveDaemonPath)
}

// removeServeAutostart unloads and deletes the LaunchDaemon (which needs
// sudo), and the LaunchAgent older installs used.
func removeServeAutostart(_ string) error {
	path, err := serveAgentPath()
	if err != nil {
		return err
	}
	exec.Command("launchctl", "unload", "-w", path).Run()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	if _, err := os.Stat(serveDaemonPath); err != nil {
		return nil
	}
	if os.Geteuid() != 0 {
		return errors.New("the start-up entry needs sudo to remove: " +
			`sudo "$(command -v wcp)" serve --uninstall`)
	}
	exec.Command("launchctl", "unload", "-w", serveDaemonPath).Run()
	if err := os.Remove(serveDaemonPath); err != nil {
		return fmt.Errorf("removing %s: %w", serveDaemonPath, err)
	}
	return nil
}

// serveAutostartNote has nothing to add on macOS.
func serveAutostartNote() string {
	return ""
}

// renderServePlist builds the launchd job for `wcp serve`, run as
// userName and logging to serve.log in dataDir.
func renderServePlist(execPath string, args []string, dataDir, userName string) string {
	var argXML strings.Builder
	for _, a := range append([]string{execPath}, args...) {
		fmt.Fprintf(&argXML, "\t\t<string>%s</string>\n", html.EscapeString(a))
	}
	runAs := ""
	if userName != "" {
		runAs = fmt.Sprintf("\t<key>UserName</key>\n\t<string>%s</string>\n",
			html.EscapeString(userName))
	}
	logPath := html.EscapeString(filepath.Join(dataDir, "serve.log"))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
	"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
%s	<key>ProgramArguments</key>
	<array>
%s	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, serveAgentLabel, runAs, argXML.String(), logPath, logPath)
}

// launchctlLoad (re)loads the job at path and enables it.
func launchctlLoad(path string) error {
	exec.Command("launchctl", "unload", path).Run()
	out, err := exec.Command("launchctl", "load", "-w", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl load: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func serveAgentPath() (string, error) {
	home, err := realHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", serveAgentLabel+".plist"), nil
}
