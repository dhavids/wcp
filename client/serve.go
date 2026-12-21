package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"wcp/utils/host"
)

// defaultServePort is the port `wcp serve` listens on.
const defaultServePort = 8081

// runServe handles `wcp serve`: it runs the wcp-host server on this
// machine's Tailscale IP. With no options it runs in this terminal;
// --install also starts it now and at every login, --uninstall stops
// that.
func runServe(args []string) int {
	port, listenHost, dataDir := defaultServePort, "", ""
	install, uninstall, background := false, false, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--data-dir":
			if i+1 >= len(args) {
				printError("--data-dir needs a folder")
				return 2
			}
			i++
			dataDir = args[i]
		case "--host":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				printError("--host needs an address to listen on, e.g. 192.168.1.5")
				return 2
			}
			i++
			listenHost = args[i]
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

	var err error
	if dataDir == "" {
		if dataDir, err = hostDataDir(); err != nil {
			printError(err.Error())
			return 1
		}
	}
	switch {
	case install:
		return installServe(dataDir, listenHost, port)
	case uninstall:
		return uninstallServe(dataDir)
	}

	// wcp stop and Ctrl+C end the server with a clean exit, so autostart
	// does not restart it
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		host.StopLog(dataDir)
		os.Exit(0)
	}()

	where := fmt.Sprintf("wcp serve on port %d", port)
	if listenHost != "" {
		where = "wcp serve on " + net.JoinHostPort(listenHost, strconv.Itoa(port))
		warnPlainHost(listenHost)
	}
	err = host.LockDataDir(dataDir, where)
	if err == nil && background {
		err = detachConsole(dataDir)
	}
	if err == nil {
		if listenHost == "" && host.TailnetIP() == "" {
			printInfo("waiting for Tailscale to come up")
		}
		err = host.Serve(dataDir, listenHost, port)
	}
	if err == nil {
		return 0
	}
	printError(err.Error())
	taken := errors.Is(err, host.ErrServerRunning) || errors.Is(err, host.ErrPortInUse)
	if errors.Is(err, host.ErrServerRunning) {
		printInfo("if it is the one started at login, wcp serve --uninstall stops it")
	}
	// A clean exit stops autostart from restarting it; wcp serve tries again
	if taken && background {
		return 0
	}
	return 1
}

// Helpers

// installServe sets the server to start when this machine starts, and
// starts it now.
func installServe(dataDir, listenHost string, port int) int {
	exe, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}
	args := []string{"serve", "--background"}
	if listenHost != "" {
		args = append(args, "--host", listenHost)
	}
	if port != defaultServePort {
		args = append(args, "--port", strconv.Itoa(port))
	}
	// At boot the home folder can resolve elsewhere, so name the data
	args = append(args, "--data-dir", dataDir)
	inUse, other := host.DataDirInUse(dataDir)
	if err := installServeAutostart(exe, args, dataDir); err != nil {
		printError("could not set up autostart: " + err.Error())
		return 1
	}

	// A note means it can't start at boot yet; the note says why
	note := serveAutostartNote()
	when := "now starts when this machine starts"
	if note != "" {
		when = "is installed"
	}
	if inUse {
		printInfo("wcp serve " + when + "; not started now, since another " +
			"server already runs on this data (" + other + ")")
	} else {
		printInfo("wcp serve " + when + ", and is running")
	}
	printInfo("data: " + dataDir)
	switch ip := host.TailnetIP(); {
	case listenHost != "":
		printInfo("listening at http://" + net.JoinHostPort(listenHost, strconv.Itoa(port)))
		warnPlainHost(listenHost)
	case ip != "":
		printInfo(fmt.Sprintf("reachable on the tailnet at http://%s:%d", ip, port))
	default:
		printWarn("Tailscale is not up yet — the server waits for it")
	}
	if note != "" {
		printWarn(note)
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
	printInfo("wcp serve stopped and no longer starts by itself")
	printInfo("data kept in " + dataDir)
	return 0
}

// warnPlainHost warns when the server listens outside the tailnet,
// where its plain http is not encrypted in transit.
func warnPlainHost(listenHost string) {
	if listenHost == host.TailnetIP() || listenHost == "127.0.0.1" ||
		listenHost == "localhost" {
		return
	}
	printWarn("serving plain http on " + listenHost + " — anything that can " +
		"reach it can try it, and tokens and filenames cross the network " +
		"unencrypted (file contents stay encrypted)")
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
		home, err := realHome()
		if err != nil {
			return "", fmt.Errorf("finding the home folder: %w", err)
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

// realHome returns the home folder of the person running wcp: the sudo
// user's when run under sudo.
func realHome() (string, error) {
	if name := os.Getenv("SUDO_USER"); name != "" && os.Geteuid() == 0 {
		if u, err := user.Lookup(name); err == nil {
			return u.HomeDir, nil
		}
	}
	return os.UserHomeDir()
}
