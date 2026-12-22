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

// defaultServePort is the port `wcp setup server` listens on.
const defaultServePort = 8081

// serveOptions are wcp setup server's options. The setup ones make a
// system setup, run as root on Linux.
type serveOptions struct {
	daemon, uninstall, background bool
	listenHost, dataDir           string
	port                          int
	portSet                       bool
	setup                         setupOptions
}

// runServe handles `wcp setup server` (and the older `wcp serve`): it
// runs the server in this terminal, on this machine's Tailscale IP.
// -d also starts it now and with the machine: for this user, or as the
// system server when run as root on Linux or given setup's options.
func runServe(args []string) int {
	opts, code := parseServeArgs(args)
	if code >= 0 {
		return code
	}
	if opts.uninstall {
		return runServer("rm", nil)
	}
	if opts.setup.listSteps {
		printSetupSteps()
		return 0
	}
	system := opts.setup.given ||
		(opts.daemon && runtime.GOOS == "linux" && isAdmin())
	if system {
		if runtime.GOOS != "linux" {
			printError("--mode, --public-host and setup's other options work on " +
				"Linux only")
			return 2
		}
		if err := opts.setup.check(); err != nil {
			printError(err.Error())
			return 2
		}
		if !isAdmin() {
			printNeedAdmin(strings.Join(append([]string{"setup", "server"}, args...),
				" "))
			return 1
		}
		return setupSystem(opts)
	}

	dataDir := opts.dataDir
	if dataDir == "" {
		var err error
		if dataDir, err = hostDataDir(); err != nil {
			printError(err.Error())
			return 1
		}
	}
	if opts.daemon {
		return installServe(dataDir, opts.listenHost, opts.port)
	}
	return serveHere(dataDir, opts.listenHost, opts.port, opts.background)
}

// Helpers

// parseServeArgs reads wcp setup server's options; code is -1 when it
// should go on, else the exit code to stop with.
func parseServeArgs(args []string) (opts serveOptions, code int) {
	opts.port = defaultServePort
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() (string, bool) {
			next := ""
			if i+1 < len(args) {
				next = args[i+1]
			}
			// - alone is a value: --cloudflare-token - asks for the token
			if next == "" || (strings.HasPrefix(next, "-") && next != "-") {
				printError(arg + " needs a value")
				return "", false
			}
			i++
			return args[i], true
		}
		var ok bool
		switch arg {
		case "-h", "--help":
			printSetupHelp()
			return opts, 0
		case "-d", "--daemon", "--install":
			opts.daemon, ok = true, true
		case "--uninstall":
			opts.uninstall, ok = true, true
		case "--background":
			opts.background, ok = true, true
		case "--data-dir":
			opts.dataDir, ok = value()
		case "--host":
			opts.listenHost, ok = value()
		case "--port":
			var port string
			if port, ok = value(); ok {
				n, err := strconv.Atoi(port)
				if err != nil || n < 1 || n > 65535 {
					printError("--port takes a number from 1 to 65535")
					return opts, 2
				}
				opts.port, opts.portSet = n, true
			}
		default:
			if !opts.setup.parse(arg, value, &ok) {
				printError("wcp setup server: unknown option " + arg)
				return opts, 2
			}
		}
		if !ok {
			return opts, 2
		}
	}
	return opts, -1
}

// serveHere runs the server in this terminal until Ctrl+C or wcp stop.
func serveHere(dataDir, listenHost string, port int, background bool) int {
	// wcp stop and Ctrl+C end the server with a clean exit, so autostart
	// does not restart it
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		host.StopLog(dataDir)
		os.Exit(0)
	}()

	where := fmt.Sprintf("wcp server on port %d", port)
	if listenHost != "" {
		where = "wcp server on " + net.JoinHostPort(listenHost, strconv.Itoa(port))
		warnPlainHost(listenHost)
	}
	err := host.LockDataDir(dataDir, where)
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
		printInfo("if it is the one started with the machine, wcp rm server stops it")
	}
	// A clean exit stops autostart from restarting it; it tries again
	if taken && background {
		return 0
	}
	return 1
}

// installServe sets the server to start when this machine starts, and
// starts it now.
func installServe(dataDir, listenHost string, port int) int {
	if runtime.GOOS != "linux" && !isAdmin() {
		printNeedAdmin("setup server -d")
		return 1
	}
	self, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}
	exe, err := serveCopyPath()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(exe), 0o755)
	}
	if err == nil && exe != self {
		err = copyExecutable(self, exe)
	}
	if err != nil {
		printError("could not copy wcp for the server: " + err.Error())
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
	conf, err := serveConfPath()
	if err == nil {
		err = serverInstall{
			Runner: serveRunner, Exe: exe, DataDir: dataDir,
			Addr:    net.JoinHostPort(listenHost, strconv.Itoa(port)),
			Tailnet: listenHost == "", conf: conf,
		}.save()
	}
	if err != nil {
		printWarn("could not write the server's config: " + err.Error())
	}

	// A note means it can't start at boot yet; the note says why
	note := serveAutostartNote()
	when := "now starts when this machine starts"
	if note != "" {
		when = "is installed"
	}
	if inUse {
		printInfo("the wcp server " + when + "; not started now, since another " +
			"server already runs on this data (" + other + ")")
	} else {
		printInfo("the wcp server " + when + ", and is running")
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
// folder is kept unless purge.
func uninstallServe(dataDir string, purge bool) int {
	if err := removeServeAutostart(dataDir); err != nil {
		printError("could not remove autostart: " + err.Error())
		return 1
	}
	if conf, err := serveConfPath(); err == nil {
		os.Remove(conf)
	}
	if exe, err := serveCopyPath(); err == nil {
		os.Remove(exe)
		os.Remove(exe + ".prev")
		os.Remove(filepath.Dir(exe))
	}
	printInfo("the wcp server stopped and no longer starts by itself")
	if purge {
		if err := os.RemoveAll(dataDir); err != nil {
			printError("could not delete " + dataDir + ": " + err.Error())
			return 1
		}
		printInfo("deleted " + dataDir)
		return 0
	}
	printInfo("data kept in " + dataDir + " (wcp rm server --purge-data deletes it)")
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

// hostDataDir returns where a personal server keeps uploads and indexes: a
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
