package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"wcp/utils/host"
)

// How a server install is started: the system service or Docker compose
// of a system setup, or a personal setup's per-OS autostart.
const (
	runnerSystemd = "systemd"
	runnerDocker  = "docker"
	runnerUser    = "systemd-user"
	runnerLaunchd = "launchd"
	runnerTask    = "task"
)

// Where a system setup's install lives on Linux.
const (
	systemConfPath = "/etc/wcp/server.json"
	systemCopyPath = "/opt/wcp/bin/wcp"
	systemUnitPath = "/etc/systemd/system/wcp-server.service"
	setupDir       = "/opt/wcp"
)

// serverInstall is one installed wcp server on this machine: how it is
// started, the copy of wcp it runs, and where it keeps its data and
// answers.
type serverInstall struct {
	Runner  string `json:"runner"`
	Exe     string `json:"exe,omitempty"`
	DataDir string `json:"data_dir,omitempty"`
	Addr    string `json:"addr,omitempty"`
	Tailnet bool   `json:"tailnet,omitempty"`
	Compose string `json:"compose,omitempty"`
	// conf is where its server.json is, or goes for an install from
	// before server.json, which old marks
	conf string
	old  bool
}

// runServer handles wcp setup|get|start|stop|restart|update|rm server
// for the server installed on this machine.
func runServer(action string, args []string) int {
	if action == "setup" {
		return runServe(args)
	}
	if action != "update" && action != "rm" && len(args) > 0 {
		printError("usage: wcp " + action + " server")
		return 2
	}
	s, ok := pickServer()
	if !ok {
		if action == "stop" {
			return stopTerminalServer()
		}
		printInfo("no wcp server is installed on this machine — wcp setup " +
			"server -d sets one up, or wcp setup server runs one in this terminal")
		if action == "get" || action == "rm" {
			return 0
		}
		return 1
	}
	switch action {
	case "get":
		return showServer(s)
	case "update":
		return updateServer(s, args)
	case "rm":
		return removeServer(s, args)
	}
	if s.needsAdmin() {
		printNeedAdmin(action + " server")
		return 1
	}
	if err := s.control(action); err != nil {
		printError("could not " + action + " " + s.label() + ": " + err.Error())
		if runtime.GOOS == "windows" {
			printNeedAdmin(action + " server")
		}
		return 1
	}
	switch action {
	case "stop":
		printInfo("stopped " + s.label() + " — it starts again when the machine " +
			"does, or with wcp start server")
	default:
		url := s.probeURL()
		if answers(url, 15*time.Second) {
			printInfo(fmt.Sprintf("%sed %s — it answers at %s", action, s.label(), url))
		} else {
			printWarn(fmt.Sprintf("%sed %s, but it does not answer at %s yet",
				action, s.label(), url))
		}
	}
	return 0
}

// Helpers

// pickServer finds the server to act on: the system one when run as root
// or when it is the only one, else the one set up for this user.
func pickServer() (serverInstall, bool) {
	var system, user serverInstall
	haveSystem, haveUser := false, false
	if runtime.GOOS == "linux" {
		system, haveSystem = loadServer(systemConfPath)
		if !haveSystem {
			system, haveSystem = oldSetupServer()
		}
	}
	if path, err := serveConfPath(); err == nil {
		user, haveUser = loadServer(path)
		if !haveUser {
			user, haveUser = oldServeServer(path)
		}
	}
	switch {
	case haveSystem && (!haveUser || isAdmin()):
		return system, true
	case haveUser:
		return user, true
	}
	return serverInstall{}, false
}

// loadServer reads the server.json at path.
func loadServer(path string) (serverInstall, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return serverInstall{}, false
	}
	var s serverInstall
	if json.Unmarshal(raw, &s) != nil || s.Runner == "" {
		return serverInstall{}, false
	}
	s.conf = path
	return s, true
}

// save writes s to its server.json.
func (s serverInstall) save() error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.conf), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.conf, append(raw, '\n'), 0o644)
}

// oldSetupServer reads a setup.sh install from before server.json from
// its systemd unit or Docker compose file.
func oldSetupServer() (serverInstall, bool) {
	s := serverInstall{conf: systemConfPath, old: true}
	if words := unitExecStart(systemUnitPath); len(words) > 0 {
		s.Runner = runnerSystemd
		s.Exe, s.DataDir, s.Addr, s.Tailnet = readServeArgs(words)
		return s, true
	}
	compose := filepath.Join(setupDir, "docker-compose.yml")
	if _, err := os.Stat(compose); err == nil {
		s.Runner, s.Compose, s.Addr = runnerDocker, compose, "127.0.0.1:8081"
		return s, true
	}
	return serverInstall{}, false
}

// unitExecStart returns the words of the ExecStart line in the systemd
// unit at path, unquoted.
func unitExecStart(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "ExecStart="); ok {
			return splitWords(rest)
		}
	}
	return nil
}

// splitWords splits a command line on spaces, keeping double-quoted
// words whole.
func splitWords(line string) []string {
	var words []string
	var word strings.Builder
	quoted, started := false, false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == '"':
			quoted, started = !quoted, true
		case c == '\\' && quoted && i+1 < len(line):
			i++
			word.WriteByte(line[i])
		case c == ' ' && !quoted:
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if started {
		words = append(words, word.String())
	}
	return words
}

// readServeArgs reads the program, data folder and address from the
// words that start a server, in wcp serve's or the server's flags.
func readServeArgs(words []string) (exe, dataDir, addr string, tailnet bool) {
	listenHost, port := "", fmt.Sprint(defaultServePort)
	for i := 1; i+1 < len(words); i++ {
		switch words[i] {
		case "-data-dir", "--data-dir":
			dataDir = words[i+1]
		case "-addr", "--addr":
			addr = words[i+1]
		case "--host":
			listenHost = words[i+1]
		case "--port":
			port = words[i+1]
		}
	}
	if addr == "" {
		addr, tailnet = net.JoinHostPort(listenHost, port), listenHost == ""
	}
	return words[0], dataDir, addr, tailnet
}

// label names the install for messages.
func (s serverInstall) label() string {
	switch s.Runner {
	case runnerSystemd:
		return "the system server (service wcp-server)"
	case runnerDocker:
		return "the system server in Docker"
	}
	return "your own wcp server"
}

// needsAdmin reports whether changing s needs root or an admin shell
// this process doesn't have. Docker is tried as is, since the docker
// group may be enough; a Windows task is tried and then explained.
func (s serverInstall) needsAdmin() bool {
	switch s.Runner {
	case runnerSystemd, runnerLaunchd:
		return !isAdmin()
	}
	return false
}

// printNeedAdmin says how to run wcp's cmd with the rights it needs.
func printNeedAdmin(cmd string) {
	if runtime.GOOS == "windows" {
		printError("this needs an administrator shell — open one and run: wcp " + cmd)
		return
	}
	printError(`this needs root — run: sudo "$(command -v wcp)" ` + cmd)
}

// control starts, stops or restarts s.
func (s serverInstall) control(action string) error {
	switch s.Runner {
	case runnerSystemd:
		return runQuiet("systemctl", action, "wcp-server")
	case runnerDocker:
		verb := []string{action}
		if action == "start" {
			verb = []string{"up", "-d"}
		}
		return runQuiet("docker", append([]string{"compose", "-f", s.Compose}, verb...)...)
	}
	return controlServe(action)
}

// runQuiet runs a command, returning its output as the error when it
// fails.
func runQuiet(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return nil
}

// probeURL is where s should answer on this machine.
func (s serverInstall) probeURL() string {
	listenHost, port, err := net.SplitHostPort(s.Addr)
	if err != nil {
		listenHost, port = "", fmt.Sprint(defaultServePort)
	}
	if s.Tailnet {
		listenHost = host.TailnetIP()
	}
	if listenHost == "" || listenHost == "0.0.0.0" || listenHost == "::" {
		listenHost = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(listenHost, port) + "/"
}

// answers reports whether url answers 200 within wait.
func answers(url string, wait time.Duration) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(wait)
	for {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// serverVersion asks the program s runs for its version; "" when it
// can't say.
func serverVersion(s serverInstall, self string) string {
	if s.Exe == "" {
		return ""
	}
	if same, err := filesEqual(s.Exe, self); err == nil && same {
		return version
	}
	args := []string{"--server", "--version"}
	if strings.HasPrefix(filepath.Base(s.Exe), "wcp-server") {
		args = []string{"--version"}
	}
	out, err := exec.Command(s.Exe, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// showServer prints what s runs, where, and whether it answers.
func showServer(s serverInstall) int {
	self, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}
	printInfo(s.label())
	url := s.probeURL()
	if answers(url, 3*time.Second) {
		printInfo("running: answers at " + url)
	} else {
		printInfo("running: no answer at " + url)
	}
	have := serverVersion(s, self)
	switch {
	case s.Runner == runnerDocker:
		printInfo("version: the image in " + s.Compose)
	case have == "":
		printInfo("version: unknown")
	case compareVersions(version, have) > 0:
		printInfo(fmt.Sprintf("version: %s — this wcp is %s, and wcp update "+
			"server%s moves it on", have, version, betaWord(version)))
	default:
		printInfo("version: " + have)
	}
	if s.Exe != "" {
		printInfo("program: " + s.Exe)
	}
	if s.DataDir != "" {
		printInfo("data: " + s.DataDir)
	}
	if s.old {
		printInfo("from before server.json — wcp update server moves it over")
	} else {
		printInfo("config: " + s.conf)
	}
	return 0
}

// betaWord is " beta" when tag is a test build, for the command that
// installs it.
func betaWord(tag string) string {
	if strings.Contains(tag, "-") {
		return " beta"
	}
	return ""
}

// updateServer puts this wcp in s's own copy and restarts s on it,
// putting the copy before back when s answered before and stops
// answering.
func updateServer(s serverInstall, args []string) int {
	beta, force := false, false
	for _, arg := range args {
		switch arg {
		case "beta":
			beta = true
		case "--force":
			force = true
		default:
			printError("usage: wcp update server [beta] [--force]")
			return 2
		}
	}
	if s.Runner == runnerDocker {
		printError("a Docker server updates with its image for now — rerun " +
			"setup (sudo wcp setup server -d --mode docker …) on a newer wcp")
		return 1
	}
	self, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if err := checkServerUpdate(s, self, beta, force); err != nil {
		if errors.Is(err, errServerCurrent) {
			printInfo(err.Error())
			return 0
		}
		printError(err.Error())
		return 1
	}
	if s.Runner != runnerUser && !isAdmin() {
		printNeedAdmin(strings.Join(append([]string{"update", "server"}, args...), " "))
		return 1
	}
	target, err := s.copyPath()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if err := moveServer(s, self, target); err != nil {
		printError(err.Error())
		return 1
	}
	s.Exe, s.old = target, false
	if err := s.save(); err != nil {
		printWarn("could not write " + s.conf + ": " + err.Error())
	}
	printInfo(fmt.Sprintf("%s now runs %s (%s)", s.label(), version, target))
	return 0
}

// removeServer stops s and stops it starting with the machine; its data
// stays unless --purge-data.
func removeServer(s serverInstall, args []string) int {
	purge := false
	for _, arg := range args {
		if arg != "--purge-data" {
			printError("usage: wcp rm server [--purge-data]")
			return 2
		}
		purge = true
	}
	system := s.Runner == runnerSystemd || s.Runner == runnerDocker
	if (system || runtime.GOOS != "linux") && !isAdmin() {
		printNeedAdmin(strings.Join(append([]string{"rm", "server"}, args...), " "))
		return 1
	}
	if system {
		return removeSystemServer(s, purge)
	}
	dataDir := s.DataDir
	if dataDir == "" {
		var err error
		if dataDir, err = hostDataDir(); err != nil {
			printError(err.Error())
			return 1
		}
	}
	return uninstallServe(dataDir, purge)
}

// errServerCurrent says the server already runs this wcp's version.
var errServerCurrent = errors.New("the server already runs this version")

// checkServerUpdate refuses an update that would put a dev build, an
// unasked-for beta or an older version on s, unless forced.
func checkServerUpdate(s serverInstall, self string, beta, force bool) error {
	if force {
		return nil
	}
	if version == "dev" {
		return errors.New("this wcp is a build from source (dev) — add --force " +
			"to put it on the server anyway")
	}
	if strings.Contains(version, "-") && !beta {
		return fmt.Errorf("this wcp is %s, a test build — wcp update server beta "+
			"puts it on the server", version)
	}
	have := serverVersion(s, self)
	if have == "" {
		return nil
	}
	switch c := compareVersions(version, have); {
	case c < 0:
		return fmt.Errorf("the server runs %s, newer than this wcp (%s) — wcp "+
			"update%s first", have, version, betaWord(have))
	case c == 0 && !s.old:
		return fmt.Errorf("%w (%s)", errServerCurrent, have)
	}
	return nil
}

// copyPath is where s keeps its own copy of wcp.
func (s serverInstall) copyPath() (string, error) {
	if s.Runner == runnerSystemd && !s.old && filepath.Base(s.Exe) == "wcp" {
		return s.Exe, nil
	}
	if s.Runner == runnerSystemd {
		return systemCopyPath, nil
	}
	return serveCopyPath()
}

// moveServer stops s, copies self to target, points s at it, and starts
// it again, undoing that when s answered before and no longer does.
func moveServer(s serverInstall, self, target string) error {
	url := s.probeURL()
	wasUp := answers(url, 0)
	if err := s.control("stop"); err != nil {
		return fmt.Errorf("stopping the server: %w", err)
	}
	prev := target + ".prev"
	hadCopy := copyFile(target, prev) == nil
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		s.control("start")
		return err
	}
	if err := copyExecutable(self, target); err != nil {
		s.control("start")
		return err
	}
	undo := func() {}
	if s.Exe != target {
		var err error
		if undo, err = s.pointAt(target); err != nil {
			s.control("start")
			return fmt.Errorf("pointing the server at %s: %w", target, err)
		}
	}
	if err := s.control("start"); err != nil || (wasUp && !answers(url, 20*time.Second)) {
		undo()
		if hadCopy {
			copyExecutable(prev, target)
		}
		s.control("restart")
		why := "it did not answer at " + url
		if err != nil {
			why = err.Error()
		}
		if !answers(url, 10*time.Second) {
			return errors.New("the new version did not start (" + why + "), and " +
				"the one it had does not answer yet either — wcp get server says " +
				"when it does")
		}
		return errors.New("the new version did not start (" + why +
			"), so the server runs the one it had again")
	}
	return nil
}

// pointAt makes what starts s run target, and returns how to undo it.
func (s serverInstall) pointAt(target string) (func(), error) {
	if s.Runner != runnerSystemd {
		return pointServe(target)
	}
	units := []string{systemUnitPath, filepath.Join(setupDir, "wcp-server.service")}
	var undos []func()
	undo := func() {
		for _, u := range undos {
			u()
		}
		runQuiet("systemctl", "daemon-reload")
	}
	for _, path := range units {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		next, err := pointUnit(string(raw), target)
		if err != nil {
			undo()
			return nil, err
		}
		if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
			undo()
			return nil, err
		}
		undos = append(undos, func() { os.WriteFile(path, raw, 0o644) })
	}
	if err := runQuiet("systemctl", "daemon-reload"); err != nil {
		undo()
		return nil, err
	}
	return undo, nil
}

// pointUnit rewrites a systemd unit's ExecStart to run target, adding
// --server where it ran the separate wcp-server program.
func pointUnit(unit, target string) (string, error) {
	lines := strings.Split(unit, "\n")
	for i, line := range lines {
		rest, ok := strings.CutPrefix(line, "ExecStart=")
		if !ok {
			continue
		}
		words := splitWords(rest)
		if len(words) == 0 {
			break
		}
		head := []string{quoteWord(target)}
		if strings.HasPrefix(filepath.Base(words[0]), "wcp-server") {
			head = append(head, "--server")
		}
		lines[i] = "ExecStart=" + strings.Join(append(head, words[1:]...), " ")
		return strings.Join(lines, "\n"), nil
	}
	return "", errors.New("the unit has no ExecStart line")
}

// quoteWord quotes word for a systemd command line when it holds a
// space or a quote.
func quoteWord(word string) string {
	if strings.ContainsAny(word, " \"\\") {
		return strconv.Quote(word)
	}
	return word
}

// stopTerminalServer stops a wcp serve running in a terminal, found by
// the data folder it holds.
func stopTerminalServer() int {
	dataDir, err := hostDataDir()
	if err != nil {
		printError(err.Error())
		return 1
	}
	_, info := host.DataDirInUse(dataDir)
	pid := host.ServerPID(dataDir)
	if pid == 0 {
		printInfo("no wcp server is running on this machine")
		return 0
	}
	terminate(pid)
	for i := 0; i < 50 && host.ServerPID(dataDir) != 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if host.ServerPID(dataDir) != 0 {
		printError("the wcp server did not stop (" + info + ")")
		return 1
	}
	os.Remove(filepath.Join(dataDir, "serve.pid"))
	printInfo("stopped the wcp server (" + info + ")")
	return 0
}
