package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"wcp/utils/host"
)

// defaultServePort is the port `wcp serve` listens on.
const defaultServePort = 8081

// runServe handles `wcp serve`: it runs the wcp-host server on this
// machine's Tailscale IP. With no options it runs in this terminal;
// --install also starts it now and at every login, --uninstall stops
// that.
func runServe(args []string) int {
	port := defaultServePort
	install, uninstall, background := false, false, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--port":
			if i+1 >= len(args) {
				printError("--port needs a value")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 65535 {
				printError("--port takes a number from 1 to 65535")
				return 2
			}
			port = n
		case "--install":
			install = true
		case "--uninstall":
			uninstall = true
		case "--background":
			background = true
		default:
			printError("wcp serve: unknown option " + args[i])
			return 2
		}
	}

	dataDir, err := hostDataDir()
	if err != nil {
		printError(err.Error())
		return 1
	}
	switch {
	case install:
		return installServe(dataDir, port)
	case uninstall:
		return uninstallServe(dataDir)
	}

	if background {
		if err := detachConsole(dataDir); err != nil {
			printError(err.Error())
			return 1
		}
	}
	if host.TailnetIP() == "" {
		printInfo("waiting for Tailscale to come up")
	}
	if err := host.ServeTailnet(dataDir, port); err != nil {
		printError(err.Error())
		return 1
	}
	return 0
}

// Helpers

// installServe sets the server to start at every login and starts it now.
func installServe(dataDir string, port int) int {
	exe, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}
	args := []string{"serve", "--background"}
	if port != defaultServePort {
		args = append(args, "--port", strconv.Itoa(port))
	}
	if err := installServeAutostart(exe, args, dataDir); err != nil {
		printError("could not set up autostart: " + err.Error())
		return 1
	}

	printInfo("wcp serve now starts at every login, and is running")
	printInfo("data: " + dataDir)
	if ip := host.TailnetIP(); ip != "" {
		printInfo(fmt.Sprintf("reachable on the tailnet at http://%s:%d", ip, port))
	} else {
		printWarn("Tailscale is not up yet — the server waits for it")
	}
	if note := serveAutostartNote(); note != "" {
		printInfo(note)
	}
	return 0
}

// uninstallServe stops the server and removes its autostart; the data
// directory is kept.
func uninstallServe(dataDir string) int {
	if err := removeServeAutostart(dataDir); err != nil {
		printError("could not remove autostart: " + err.Error())
		return 1
	}
	printInfo("wcp serve stopped and no longer starts at login")
	printInfo("data kept in " + dataDir)
	return 0
}

// hostDataDir returns where `wcp serve` keeps uploads and indexes: a
// per-user folder, so no admin rights are needed.
func hostDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, "wcp", "host"), nil
		}
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "wcp", "host"), nil
	}
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "wcp", "host"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "wcp", "host"), nil
}
