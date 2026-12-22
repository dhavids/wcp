package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/config"
	"wcp/utils/host"
	"wcp/utils/index"
)

const (
	// bareDataDir is where a setup.sh (systemd) install keeps its data.
	bareDataDir = "/var/lib/wcp"

	// adminUsage is wcp admin's usage text.
	adminUsage = `usage: wcp admin <command> [--docker <name> | --data-dir <dir>]
                 [--host <address devices use>]
  users                      list users with their storage use and cap
  reset <user>               new token and a join line; signs out every
                             device and browser of that user
  quota <user> <size>        change a user's storage cap, e.g. 2gb
  retention <days>           change how many days temp codes last, e.g. 7
  log [n] [-f]               the server's last 20 (or n) requests; -f
                             keeps printing new ones
  routes [--public <url>] [--tailnet <url>]
                             show or record the addresses devices use;
                             none clears one
  debug [<time> | off]       log every request with its time, e.g. for
                             10m (at most 24h); wcp admin log shows them
`
)

// adminCommands are wcp admin's commands, as its usage lists them.
var adminCommands = []string{
	"users", "reset", "quota", "retention", "log", "routes", "debug",
}

// adminTarget is the server install that wcp admin and wcp add work on:
// a Docker container, or a data directory on this machine.
type adminTarget struct {
	container string
	dataDir   string
	// host is the address devices use, from --host
	host string
	// system is set when dataDir belongs to a system service, whose
	// files are handed back to it after each change
	system bool
}

// runAdmin handles `wcp admin`: it manages the server installed on this
// machine, wherever its data lives.
func runAdmin(args []string) int {
	rest, target, err := parseAdminTarget(args)
	if err != nil {
		printError(err.Error())
		return 2
	}
	if len(rest) == 0 {
		fmt.Print(adminUsage)
		return 2
	}

	switch cmd, rest := rest[0], rest[1:]; {
	case cmd == "users" && len(rest) == 0:
		return target.run("--list-users")
	case cmd == "reset" && len(rest) == 1:
		return runAdminReset(target, rest[0])
	case cmd == "quota" && len(rest) == 2:
		return target.run("--set-quota", rest...)
	case cmd == "retention" && len(rest) == 1:
		return target.run("--set-retention", rest...)
	case cmd == "log":
		return runAdminLog(target, rest)
	case cmd == "routes" && validRouteArgs(rest):
		return target.run("--set-routes", rest...)
	case cmd == "debug" && len(rest) == 0:
		return target.run("--set-debug")
	case cmd == "debug" && len(rest) == 1:
		return target.run("--set-debug", "-for", rest[0])
	default:
		fmt.Print(adminUsage)
		return 2
	}
}

// validRouteArgs reports whether args are only --public and --tailnet,
// each with a value.
func validRouteArgs(args []string) bool {
	if len(args)%2 != 0 {
		return false
	}
	for i := 0; i < len(args); i += 2 {
		if name := strings.TrimLeft(args[i], "-"); name != "public" && name != "tailnet" {
			return false
		}
	}
	return true
}

// runAdminLog prints the server's request log: the last 20 lines, or
// the last n, and with -f keeps printing new ones.
func runAdminLog(target adminTarget, args []string) int {
	lines, follow := "20", false
	for _, arg := range args {
		switch {
		case arg == "-f" || arg == "--follow":
			follow = true
		case strings.Trim(arg, "0123456789") == "":
			lines = arg
		default:
			fmt.Print(adminUsage)
			return 2
		}
	}
	runArgs := []string{"-lines", lines}
	if follow {
		runArgs = append(runArgs, "-follow")
	}
	return target.run("--show-log", runArgs...)
}

// runAdminReset issues user a new token and prints a join line for it.
// The line carries the user's key only when this machine is signed in
// as that user; otherwise devices keep the key they already have.
func runAdminReset(target adminTarget, user string) int {
	if err := config.ValidateUsername(user); err != nil {
		printError(err.Error())
		return 1
	}
	routes := target.routes()
	hostURL := target.joinHost(routes, func() string {
		if signedIn := publicWcpHost(&Flags{}); signedIn != "" {
			return signedIn
		}
		return tailnetHostURL(defaultServePort)
	})
	if hostURL == "" {
		printError("no server address - sign this machine in, or start Tailscale")
		return 1
	}

	token, err := target.issueToken(user, false)
	if err != nil {
		printError(err.Error())
		return 1
	}
	bundle := joinBundle{Host: hostURL, User: user, Token: token}
	if stored, _ := config.ReadStoredUser(); stored == user {
		bundle.Key, _ = config.ReadStoredKey()
		if err := config.WriteStoredToken(token); err != nil {
			printError(err.Error())
			return 1
		}
	}

	var life time.Duration
	line, err := sealInvite(bundle, func(sealed []byte) (code string, err error) {
		code, life, err = target.storeInvite(hostURL, user, token, sealed)
		return code, err
	})
	if err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(fmt.Sprintf("new token for %s - every device and browser of theirs "+
		"is signed out", user))
	if bundle.Key == "" {
		printInfo("the line has no key: devices that join keep the key they have")
	}
	printJoinLine(line, life)
	printTailnetJoinLine(line, hostURL, routes.Tailnet)
	printInfo("after one device joins, wcp invite there prints lines for the others")
	return 0
}

// Helpers

// parseAdminTarget takes --docker, --data-dir and --host out of args and
// finds the install they name, or the one on this machine.
func parseAdminTarget(args []string) ([]string, adminTarget, error) {
	var rest []string
	var target adminTarget
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--docker", "--data-dir", "--host":
			if i+1 >= len(args) {
				return nil, target, fmt.Errorf("%s needs a value", args[i])
			}
			switch value := args[i+1]; args[i] {
			case "--docker":
				target.container = value
			case "--data-dir":
				target.dataDir = value
			default:
				target.host = strings.TrimSuffix(value, "/")
			}
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	if target.container != "" || target.dataDir != "" {
		if target.dataDir != "" {
			// root writes anywhere, so its files go back to the folder's owner
			target.system = !canWriteDir(target.dataDir) || os.Geteuid() == 0
		}
		return rest, target, target.check()
	}
	found, err := findAdminTarget()
	found.host = target.host
	return rest, found, err
}

// canWriteDir reports whether this user can write in dir; a folder not
// made yet counts as theirs.
func canWriteDir(dir string) bool {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return true
	}
	probe, err := os.CreateTemp(dir, ".wcp-write-check-*")
	if err != nil {
		return false
	}
	probe.Close()
	os.Remove(probe.Name())
	return true
}

// findAdminTarget looks for a running Docker container named wcp, then
// this user's wcp serve data, then a setup.sh install, and otherwise
// uses (and creates) this user's wcp serve data.
func findAdminTarget() (adminTarget, error) {
	if _, err := exec.LookPath("docker"); err == nil {
		out, err := exec.Command("docker", "ps", "--filter", "name=^wcp$",
			"--format", "{{.Names}}").Output()
		if err == nil && strings.TrimSpace(string(out)) == "wcp" {
			return adminTarget{container: "wcp"}, nil
		}
	}
	dir, err := hostDataDir()
	if err != nil {
		return adminTarget{}, fmt.Errorf("finding the wcp serve data: %w", err)
	}
	// Your own wcp serve data comes before a system install beside it
	if _, err := os.Stat(dir); err == nil {
		return adminTarget{dataDir: dir}, nil
	}
	if runtime.GOOS == "linux" {
		if _, err := os.Lstat(bareDataDir); err == nil {
			target := adminTarget{dataDir: bareDataDir, system: true}
			return target, target.check()
		}
	}
	return adminTarget{dataDir: dir}, nil
}

// check reports a system install that needs sudo to change.
func (t adminTarget) check() error {
	if t.system && runtime.GOOS != "windows" && os.Geteuid() != 0 {
		return fmt.Errorf("the server's data in %s belongs to its service - "+
			"run this with sudo \"$(command -v wcp)\" …", t.dataDir)
	}
	return nil
}

// label names the install for messages.
func (t adminTarget) label() string {
	if t.container != "" {
		return "Docker container " + t.container
	}
	return t.dataDir
}

// run runs one of the server's admin commands against the install,
// printing its output.
func (t adminTarget) run(cmd string, args ...string) int {
	if t.container != "" {
		full := append([]string{"exec", t.container, "/wcp-server", cmd,
			"-data-dir", "/data"}, args...)
		var stderr bytes.Buffer
		c := exec.Command("docker", full...)
		c.Stdout, c.Stderr = os.Stdout, &stderr
		err := c.Run()
		msg := stderr.String()
		// An older server lists its flags for a command it doesn't know
		if strings.Contains(msg, "flag provided but not defined") {
			printError(fmt.Sprintf("the server in %s is older than this wcp and "+
				"has no %s - update its image first", t.label(), cmd))
			return 1
		}
		os.Stderr.WriteString(msg)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		if err != nil {
			printError("docker: " + err.Error())
			return 1
		}
		return 0
	}
	code := host.Run(append([]string{cmd, "-data-dir", t.dataDir}, args...), version)
	t.handBack()
	return code
}

// issueToken creates user (when create is set) or resets their token,
// returning the new token.
func (t adminTarget) issueToken(user string, create bool) (string, error) {
	if t.container != "" {
		return t.dockerToken(user, create)
	}
	defer t.handBack()
	store, err := index.NewStore(t.dataDir)
	if err != nil {
		return "", fmt.Errorf("opening %s: %w", t.label(), err)
	}
	var token string
	switch {
	case create && store.HasUser(user):
		return "", fmt.Errorf("%s already exists - wcp admin reset %s signs "+
			"them in again, wcp invite adds a device", user, user)
	case !create && !store.HasUser(user):
		return "", fmt.Errorf("no user %s in %s", user, t.label())
	case create:
		if err = store.CreateUser(user); err == nil {
			token, err = store.NewToken(user)
		}
	default:
		token, err = store.ResetToken(user)
	}
	if err != nil {
		return "", fmt.Errorf("issuing a token for %s: %w", user, err)
	}
	return token, nil
}

// dockerToken runs --add-user or --new-token in the container and reads
// the token back from its output.
func (t adminTarget) dockerToken(user string, create bool) (string, error) {
	cmd := "--new-token"
	if create {
		cmd = "--add-user"
	}
	var stderr bytes.Buffer
	c := exec.Command("docker", "exec", t.container, "/wcp-server", cmd,
		"-data-dir", "/data", user)
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", t.label(), msg)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if token, ok := strings.CutPrefix(line, "token: "); ok {
			return strings.TrimSpace(token), nil
		}
	}
	return "", fmt.Errorf("%s printed no token", t.label())
}

// storeInvite saves a sealed join bundle and returns its code and how
// long it works: straight into the data directory, or through the
// server for a container.
func (t adminTarget) storeInvite(
	hostURL, user, token string, sealed []byte,
) (string, time.Duration, error) {
	if t.container != "" {
		ctx, cancel := context.WithTimeout(context.Background(), backend.RetrieveMaxTime)
		defer cancel()
		code, life, err := backend.CreateInvite(ctx, hostURL, user, token, sealed, 0)
		if err != nil {
			return "", 0, fmt.Errorf("storing the join line through %s "+
				"(pass the address devices use with --host): %w", hostURL, err)
		}
		return code, life, nil
	}
	defer t.handBack()
	store, err := index.NewStore(t.dataDir)
	if err != nil {
		return "", 0, fmt.Errorf("opening %s: %w", t.label(), err)
	}
	now := time.Now()
	code, expires, err := store.InviteSet(user, sealed, 0, now)
	if err != nil {
		return "", 0, fmt.Errorf("storing the join line: %w", err)
	}
	return code, expires.Sub(now), nil
}

// routes returns the addresses the server saved for devices to use,
// empty when none are set or they can't be read.
func (t adminTarget) routes() host.Routes {
	if t.container == "" {
		routes, _ := host.ReadRoutes(t.dataDir)
		return routes
	}
	var routes host.Routes
	out, err := exec.Command("docker", "exec", t.container, "/wcp-server",
		"--set-routes", "-data-dir", "/data").Output()
	if err != nil {
		return routes
	}
	for _, line := range strings.Split(string(out), "\n") {
		name, value, _ := strings.Cut(line, ":")
		if value = strings.TrimSpace(value); value == "(none)" {
			continue
		}
		switch name {
		case "public":
			routes.Public = value
		case "tailnet":
			routes.Tailnet = value
		}
	}
	return routes
}

// joinHost picks the address a join line names: --host, else the
// public then the tailnet address the server saved, else fallback's.
// A server behind Tailscale Serve or a tunnel listens on 127.0.0.1, so
// its tailnet IP and port would not answer.
func (t adminTarget) joinHost(routes host.Routes, fallback func() string) string {
	for _, address := range []string{t.host, routes.Public, routes.Tailnet} {
		if address != "" {
			return address
		}
	}
	return fallback()
}

// handBack gives a system install's files back to its service after
// they were changed as root.
func (t adminTarget) handBack() {
	if !t.system || runtime.GOOS != "linux" {
		return
	}
	dir := strings.TrimSuffix(t.dataDir, "/") + "/"
	out, err := exec.Command("chown", "-R", "--reference="+dir, dir).CombinedOutput()
	if err != nil {
		printWarn("could not hand files back to the server: " +
			strings.TrimSpace(string(out)))
	}
}

// tailnetHostURL is this machine's wcp serve address on the tailnet, or
// "" when Tailscale is not up.
func tailnetHostURL(port int) string {
	ip := host.TailnetIP()
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d", ip, port)
}
