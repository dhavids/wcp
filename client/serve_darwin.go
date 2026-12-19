//go:build darwin

package main

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const serveAgentLabel = "wcp.serve"

// installServeAutostart writes and loads a LaunchAgent for `wcp serve`;
// launchd starts it at login and restarts it if it stops.
func installServeAutostart(execPath string, args []string, dataDir string) error {
	path, err := serveAgentPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}

	var argXML strings.Builder
	for _, a := range append([]string{execPath}, args...) {
		fmt.Fprintf(&argXML, "\t\t<string>%s</string>\n", html.EscapeString(a))
	}
	logPath := html.EscapeString(filepath.Join(dataDir, "serve.log"))
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
	"http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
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
`, serveAgentLabel, argXML.String(), logPath, logPath)
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return err
	}

	exec.Command("launchctl", "unload", path).Run()
	out, err := exec.Command("launchctl", "load", "-w", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl load: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// removeServeAutostart unloads and deletes the LaunchAgent.
func removeServeAutostart(_ string) error {
	path, err := serveAgentPath()
	if err != nil {
		return err
	}
	exec.Command("launchctl", "unload", "-w", path).Run()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// serveAutostartNote has nothing to add on macOS.
func serveAutostartNote() string {
	return ""
}

func serveAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", serveAgentLabel+".plist"), nil
}
