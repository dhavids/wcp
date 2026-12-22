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
			`Mac: sudo "$(command -v wcp)" setup server -d`)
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
		return fmt.Errorf("finding the old LaunchAgent: %w", err)
	}
	exec.Command("launchctl", "bootout", "gui/"+owner.Uid+"/"+serveAgentLabel).Run()
	if err := os.Remove(agent); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing %s: %w", agent, err)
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
	<key>UserName</key>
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
`, serveAgentLabel, html.EscapeString(owner.Username), argXML.String(),
		logPath, logPath)
	if err := os.WriteFile(serveDaemonPath, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", serveDaemonPath, err)
	}

	exec.Command("launchctl", "unload", serveDaemonPath).Run()
	out, err := exec.Command("launchctl", "load", "-w", serveDaemonPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl load: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// removeServeAutostart unloads and deletes the LaunchDaemon (which needs
// sudo), and the LaunchAgent older installs used.
func removeServeAutostart(_ string) error {
	path, err := serveAgentPath()
	if err != nil {
		return fmt.Errorf("finding the old LaunchAgent: %w", err)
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
			`sudo "$(command -v wcp)" rm server`)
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

// restartServeAutostart restarts the LaunchDaemon's server so it runs an
// updated binary; restarted is false when none is installed. It needs
// root, and says the sudo command otherwise.
func restartServeAutostart() (restarted bool, err error) {
	if _, err := os.Stat(serveDaemonPath); err != nil {
		return false, nil
	}
	kick := []string{"kickstart", "-k", "system/" + serveAgentLabel}
	if os.Geteuid() != 0 {
		return true, errors.New("restart it with: sudo launchctl " + strings.Join(kick, " "))
	}
	return true, exec.Command("launchctl", kick...).Run()
}

// serveAgentPath is where older installs put the LaunchAgent.
func serveAgentPath() (string, error) {
	home, err := realHome()
	if err != nil {
		return "", fmt.Errorf("finding the home folder: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", serveAgentLabel+".plist"), nil
}

// serveSupportDir is where wcp setup server -d keeps its server.json and
// the server's own copy of wcp.
const serveSupportDir = "/Library/Application Support/wcp"

// serveRunner is how wcp setup server -d starts the server here.
const serveRunner = runnerLaunchd

// serveConfPath is where wcp setup server -d keeps its server.json.
func serveConfPath() (string, error) {
	return filepath.Join(serveSupportDir, "server.json"), nil
}

// serveCopyPath is where wcp setup server -d keeps the server's own copy
// of wcp.
func serveCopyPath() (string, error) {
	return filepath.Join(serveSupportDir, "server", "wcp"), nil
}

// oldServeServer reads a wcp setup server -d from before server.json
// from its LaunchDaemon.
func oldServeServer(conf string) (serverInstall, bool) {
	words := plistArgs()
	if len(words) == 0 {
		return serverInstall{}, false
	}
	s := serverInstall{Runner: runnerLaunchd, conf: conf, old: true}
	s.Exe, s.DataDir, s.Addr, s.Tailnet = readServeArgs(words)
	return s, true
}

// plistArgs returns the LaunchDaemon's ProgramArguments.
func plistArgs() []string {
	raw, err := os.ReadFile(serveDaemonPath)
	if err != nil {
		return nil
	}
	_, rest, ok := strings.Cut(string(raw), "<key>ProgramArguments</key>")
	if !ok {
		return nil
	}
	rest, _, _ = strings.Cut(rest, "</array>")
	var words []string
	for {
		_, after, ok := strings.Cut(rest, "<string>")
		if !ok {
			return words
		}
		word, next, _ := strings.Cut(after, "</string>")
		words = append(words, html.UnescapeString(word))
		rest = next
	}
}

// controlServe starts, stops or restarts the LaunchDaemon's server.
func controlServe(action string) error {
	service := "system/" + serveAgentLabel
	switch action {
	case "stop":
		return runQuiet("launchctl", "kill", "TERM", service)
	case "restart":
		return runQuiet("launchctl", "kickstart", "-k", service)
	}
	return runQuiet("launchctl", "kickstart", service)
}

// pointServe makes the LaunchDaemon run target, and returns how to undo
// it.
func pointServe(target string) (func(), error) {
	raw, err := os.ReadFile(serveDaemonPath)
	if err != nil {
		return nil, err
	}
	words := plistArgs()
	if len(words) == 0 {
		return nil, errors.New("the LaunchDaemon has no ProgramArguments")
	}
	old := "<string>" + html.EscapeString(words[0]) + "</string>"
	next := strings.Replace(string(raw), old,
		"<string>"+html.EscapeString(target)+"</string>", 1)
	reload := func(plist []byte) error {
		if err := os.WriteFile(serveDaemonPath, plist, 0o644); err != nil {
			return err
		}
		exec.Command("launchctl", "unload", serveDaemonPath).Run()
		return runQuiet("launchctl", "load", "-w", serveDaemonPath)
	}
	if err := reload([]byte(next)); err != nil {
		reload(raw)
		return nil, err
	}
	return func() { reload(raw) }, nil
}
