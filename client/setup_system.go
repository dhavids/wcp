package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"wcp/utils"
	"wcp/utils/host"
)

// setupOptions are the options of a system setup.
type setupOptions struct {
	mode, network, addr, container, tailnetPort string
	publicHost, cfToken, only, skip, start      string
	build, overwriteDNS, listSteps, given       bool
}

// systemSetup is one run of a system setup, as root on Linux, with its
// files in setupDir.
type systemSetup struct {
	setupOptions
	listenAddr, dataDir string
	adopted             bool
}

// setupStep is one step of a system setup.
type setupStep struct {
	name, about string
	run         func(*systemSetup) error
}

// setupSteps are a system setup's steps, in the order they run.
var setupSteps = []setupStep{
	{"install-req", "Install whatever --mode/--network need (docker, tailscale)",
		(*systemSetup).installReq},
	{"copy", "Put this wcp in /opt/wcp/bin as the server's own copy, unless " +
		"that one is newer", (*systemSetup).copySelf},
	{"generate", "Write the systemd unit or the Docker files", (*systemSetup).generate},
	{"up", "Start the server from them, and write /etc/wcp/server.json",
		(*systemSetup).up},
	{"adopt", "Offer to move the users of a personal server on this box into " +
		"this one", (*systemSetup).adopt},
	{"serve", "Tailscale Serve on --tailnet-port, picked on its own with " +
		"--public-host (skipped without either)", (*systemSetup).serve},
	{"tunnel", "Publish --public-host through a Cloudflare Tunnel (skipped " +
		"without it)", (*systemSetup).tunnel},
	{"routes", "Tell the server its public and tailnet addresses, so devices " +
		"can pick the tailnet one when they are on it", (*systemSetup).routes},
	{"verify", "Check the server answers locally, on the tailnet and at " +
		"--public-host", (*systemSetup).verify},
}

// setupSystem sets up the system server: setup's steps, in order, with
// --only, --skip and --start picking which run.
func setupSystem(opts serveOptions) int {
	s := &systemSetup{setupOptions: opts.setup, dataDir: opts.dataDir}
	if s.mode == "" {
		s.mode = "bare"
	}
	s.listenAddr = s.addr
	if s.listenAddr == "" && (opts.listenHost != "" || opts.portSet) {
		s.listenAddr = net.JoinHostPort(opts.listenHost, strconv.Itoa(opts.port))
	}
	// Behind a tunnel only cloudflared on this box needs to reach wcp
	if s.listenAddr == "" && s.network == "" && s.publicHost != "" {
		s.listenAddr = "127.0.0.1:8081"
	}
	if err := os.MkdirAll(setupDir, 0o755); err != nil {
		printError(err.Error())
		return 1
	}
	started := s.start == ""
	for _, step := range setupSteps {
		started = started || step.name == stepList(s.start)[0]
		if !s.shouldRun(step.name, started) {
			continue
		}
		if err := step.run(s); err != nil {
			printError(step.name + ": " + err.Error())
			printInfo("once that is fixed, the same command with --start " +
				step.name + " goes on from there")
			return 1
		}
	}
	s.printDone()
	return 0
}

// check reports a --mode or step name setup does not know.
func (o setupOptions) check() error {
	if o.mode != "" && o.mode != "bare" && o.mode != "docker" {
		return errors.New("--mode takes bare or docker")
	}
	for _, name := range append(stepList(o.only+","+o.skip), stepList(o.start)...) {
		if !knownStep(name) {
			return errors.New("no setup step " + name + " - wcp setup server " +
				"--list-steps lists them")
		}
	}
	return nil
}

// parse reads arg when it is one of setup's options, taking its value
// from value and setting ok when it read one; false when it is not one.
func (o *setupOptions) parse(arg string, value func() (string, bool), ok *bool) bool {
	text := map[string]*string{
		"--mode": &o.mode, "--network": &o.network, "--addr": &o.addr,
		"--container": &o.container, "--tailnet-port": &o.tailnetPort,
		"--public-host": &o.publicHost, "--cloudflare-token": &o.cfToken,
		"--only": &o.only, "--skip": &o.skip, "--start": &o.start,
	}
	switch {
	case text[arg] != nil:
		*text[arg], *ok = value()
	case arg == "--build":
		o.build, *ok = true, true
	case arg == "--overwrite-dns":
		o.overwriteDNS, *ok = true, true
	case arg == "--list-steps":
		o.listSteps, *ok = true, true
		return true
	case arg == "--beta":
		printError("--beta: run wcp update beta first; setup puts this wcp " +
			"on the server")
		return true
	default:
		return false
	}
	o.given = true
	return true
}

// printSetupHelp prints wcp setup server's options.
func printSetupHelp() {
	fmt.Print(`Usage: wcp setup server [-d] [options]

Runs the wcp server in this terminal; -d keeps it running and starts it
with the machine. Run as yourself, it is your own server, with its data
in your folder. Run as root on Linux (sudo "$(command -v wcp)" setup
server -d ...), it is the system server: its files in /opt/wcp, its data
in /var/lib/wcp, and with --public-host a Cloudflare Tunnel.

Options:
  -d, --daemon         keep it running, and start it with the machine
  --host <ip>          listen on this address instead of the Tailscale IP
  --port N             listen on port N (default 8081)
  --data-dir DIR       keep the data in DIR

System setup (Linux, as root):
  --mode MODE          bare (a system service, the default) or docker
  --network tailscale  listen on this box's tailnet IP
  --addr ADDR          listen address (default :8081, or 127.0.0.1:8081
                       with --public-host, so only the tunnel reaches it)
  --container NAME     Docker: the container's name
  --build              Docker: build the image from the source in /opt/wcp
  --tailnet-port PORT  also serve wcp to the tailnet over HTTPS on PORT
                       with Tailscale Serve, or none to not; with
                       --public-host it is picked on its own (443, else 8443)
  --public-host HOST   publish wcp at https://HOST through a Cloudflare
                       Tunnel, and check it answers
  --overwrite-dns      point HOST at this box's tunnel even if its DNS
                       record routes somewhere else today
  --cloudflare-token T use a tunnel made in the Cloudflare dashboard, with
                       its token T (- asks for it)
  --only STEPS         run only these comma-separated steps
  --skip STEPS         run every step but these
  --start STEP         go on from this step
  --list-steps         list the steps
`)
}

// printSetupSteps lists a system setup's steps.
func printSetupSteps() {
	fmt.Println("Steps (run in this order):")
	for _, step := range setupSteps {
		fmt.Printf("  %-12s %s\n", step.name, step.about)
	}
}

// installReq installs Docker for --mode docker and Tailscale for
// --network tailscale, when this box lacks them.
func (s *systemSetup) installReq() error {
	var reqs []string
	if s.mode == "docker" && exec.Command("docker", "compose", "version").Run() != nil {
		reqs = append(reqs, "docker")
	}
	if _, err := exec.LookPath("tailscale"); err != nil && s.network == "tailscale" {
		reqs = append(reqs, "tailscale")
	}
	if len(reqs) == 0 {
		printInfo("install-req: nothing to install")
		return nil
	}
	dir, err := os.MkdirTemp("", "wcp-setup-")
	if err != nil {
		return fmt.Errorf("making a folder for the installers: %w", err)
	}
	defer os.RemoveAll(dir)
	err = fs.WalkDir(utils.Scripts, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := utils.Scripts.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o755)
	})
	if err != nil {
		return fmt.Errorf("writing the installers: %w", err)
	}
	script := filepath.Join(dir, "sh", "install-req.sh")
	return runLoud("bash", append([]string{script}, reqs...)...)
}

// copySelf puts this wcp in systemCopyPath, the server's own copy,
// unless that one is already this version or newer.
func (s *systemSetup) copySelf() error {
	self, err := resolvedExecutable()
	if err != nil {
		return err
	}
	if self == systemCopyPath {
		printInfo("copy: the server runs this wcp (" + version + ")")
		return nil
	}
	have := serverVersion(serverInstall{Exe: systemCopyPath}, self)
	switch {
	case have == version && version != "dev":
		printInfo("copy: the server's wcp is already " + have)
		return nil
	case have != "" && have != "dev" && version != "dev" &&
		compareVersions(have, version) > 0:
		printInfo("copy: the server's wcp is " + have + ", newer than this one (" +
			version + ") - keeping it")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(systemCopyPath), 0o755); err != nil {
		return fmt.Errorf("making %s: %w", filepath.Dir(systemCopyPath), err)
	}
	if err := copyExecutable(self, systemCopyPath); err != nil {
		return err
	}
	was := ""
	if have != "" {
		was = ", was " + have
	}
	printInfo("copy: put wcp " + version + " in " + systemCopyPath + was)
	return nil
}

// generate writes the systemd unit or the Docker files into setupDir,
// the unit running the server's copy of wcp.
func (s *systemSetup) generate() error {
	if _, err := os.Stat(systemCopyPath); err != nil {
		return errors.New("no wcp in " + systemCopyPath + " - run the copy step")
	}
	if s.build {
		if _, err := os.Stat(filepath.Join(setupDir, "go.mod")); err != nil {
			return errors.New("--build needs wcp's source in " + setupDir +
				" - setup.sh fetches it there")
		}
	}
	notes, err := host.WriteInstallFiles(setupDir, host.InstallFiles{
		Mode: s.mode, Exe: systemCopyPath, DataDir: s.dataDir,
		Addr: s.listenAddr, Container: s.container, Network: s.network,
		Build: s.build, Version: version,
	})
	if err != nil {
		return fmt.Errorf("writing the files: %w", err)
	}
	for _, note := range notes {
		printInfo("generate: " + note)
	}
	return nil
}

// up starts the server from the files generate wrote, and records it in
// systemConfPath.
func (s *systemSetup) up() error {
	if s.mode == "docker" {
		args := []string{"compose", "up", "-d"}
		if _, err := os.Stat(filepath.Join(setupDir, "Dockerfile")); err == nil {
			args = append(args, "--build")
		}
		cmd := exec.Command("docker", args...)
		cmd.Dir = setupDir
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("docker compose up: %w", err)
		}
		err := serverInstall{
			Runner: runnerDocker, Addr: s.localAddr(), conf: systemConfPath,
			Compose: filepath.Join(setupDir, "docker-compose.yml"),
		}.save()
		if err != nil {
			return fmt.Errorf("writing %s: %w", systemConfPath, err)
		}
		printInfo("up: docker: wcp started")
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(setupDir, "wcp-server.service"))
	if err != nil {
		return fmt.Errorf("reading the unit generate wrote: %w", err)
	}
	if err := os.WriteFile(systemUnitPath, raw, 0o644); err != nil {
		return fmt.Errorf("installing the unit: %w", err)
	}
	// restart, not start: a rerun changes the unit a running server ignores
	for _, args := range [][]string{
		{"daemon-reload"}, {"enable", "wcp-server"}, {"restart", "wcp-server"},
	} {
		if err := runQuiet("systemctl", args...); err != nil {
			return err
		}
	}
	err = serverInstall{
		Runner: runnerSystemd, Exe: systemCopyPath, DataDir: unitDataDir(),
		Addr: s.localAddr(), conf: systemConfPath,
	}.save()
	if err != nil {
		return fmt.Errorf("writing %s: %w", systemConfPath, err)
	}
	// older setups ran a separate wcp-server program
	os.Remove(filepath.Join(setupDir, "wcp-server"))
	os.Remove(filepath.Join(setupDir, ".wcp-server-tag"))
	printInfo("up: systemd: wcp-server enabled and started")
	return nil
}

// adopt offers to move the users and files of a personal server on this
// box into the system one, and stops it once the person says yes: two
// servers on one box would split users between two addresses.
func (s *systemSetup) adopt() error {
	units, _ := filepath.Glob("/root/.config/systemd/user/wcp-serve.service")
	more, _ := filepath.Glob("/home/*/.config/systemd/user/wcp-serve.service")
	units = append(units, more...)
	if len(units) == 0 {
		return nil
	}
	unit := units[0]
	out, err := exec.Command("stat", "-c", "%U", unit).Output()
	if err != nil {
		return fmt.Errorf("finding who owns %s: %w", unit, err)
	}
	owner := strings.TrimSpace(string(out))
	words := unitExecStart(unit)
	if len(words) == 0 {
		return nil
	}
	_, src, _, _ := readServeArgs(words)
	if s.mode == "docker" {
		printWarn("adopt: " + owner + " runs a personal server (data in " + src + ")")
		printInfo("adopt: its users stay there; wcp rm server, run as " + owner +
			", stops it")
		return nil
	}
	dir := unitDataDir()
	entries, err := os.ReadDir(src)
	if src == "" || src == dir || err != nil {
		return nil
	}
	var users []string
	for _, entry := range entries {
		if entry.IsDir() {
			users = append(users, entry.Name())
		}
	}
	list := strings.Join(users, " ")
	if list == "" {
		list = "none"
	}
	printWarn("adopt: " + owner + " also runs a personal wcp server")
	printInfo("adopt: its data is in " + src + " (users: " + list + ")")
	for _, name := range users {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			printError("adopt: this server already has a user " + name +
				"; move by hand")
			return nil
		}
	}
	if !askYes("Move its users and files to this server, and stop it? [Y/n] ") {
		printInfo("adopt: left as it is; wcp rm server, run as " + owner +
			", stops it")
		return nil
	}
	// The user's systemd runs only while they are logged in or lingering
	err = exec.Command("systemctl", "--user", "--machine="+owner+"@", "disable",
		"--now", "wcp-serve.service").Run()
	if err != nil {
		exec.Command("pkill", "-u", owner, "-f", "wcp serve").Run()
	}
	os.Remove(filepath.Join(filepath.Dir(unit), "default.target.wants",
		"wcp-serve.service"))
	if err := runQuiet("systemctl", "stop", "wcp-server"); err != nil {
		return err
	}
	if err := runQuiet("cp", "-a", src+"/.", dir+"/"); err != nil {
		return err
	}
	os.Remove(filepath.Join(dir, "server.lock"))
	os.Remove(filepath.Join(dir, "server.info"))
	// The service's user owns its data folder; the copies are the owner's
	if err := runQuiet("chown", "-R", "--reference="+dir+"/", dir+"/"); err != nil {
		return err
	}
	if err := runQuiet("systemctl", "start", "wcp-server"); err != nil {
		return err
	}
	os.Remove(unit)
	// Its record and copy sit beside its data
	conf := filepath.Join(filepath.Dir(src), "server.json")
	if old, ok := loadServer(conf); ok && old.DataDir == src {
		os.Remove(conf)
		if strings.HasPrefix(old.Exe, filepath.Join(filepath.Dir(src), "server")) {
			os.Remove(old.Exe)
			os.Remove(old.Exe + ".prev")
			os.Remove(filepath.Dir(old.Exe))
		}
	}
	printInfo("adopt: moved " + list + " to " + dir + "; " + src +
		" is left as a backup")
	s.adopted = true
	return nil
}

// printDone says how to add the first user, with the address devices use
// and the wcp client on this box, or how to install one.
func (s *systemSetup) printDone() {
	addr, saved := s.deviceAddr()
	client := setupClient()
	printInfo("done")
	if client == "" {
		fmt.Println("Install the wcp client on this machine:")
		fmt.Println("  curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/" +
			"install.sh | bash")
		client = "~/.local/bin/wcp"
	}
	wcp := "wcp"
	if s.mode == "bare" {
		// The server's data is root's to change, so add needs sudo
		wcp = "sudo " + client
	}
	fmt.Println("Add a user (alice here), then sign their devices in with the line " +
		"it prints:")
	if saved {
		// add user takes the address the server saved for devices
		fmt.Printf("  %s add user alice\n", wcp)
	} else {
		fmt.Printf("  %s add user alice --host %s\n", wcp, addr)
	}
	if s.adopted {
		fmt.Println("Devices already signed in to the moved server switch with:")
		fmt.Println("  wcp set host " + addr)
	}
}

// deviceAddr is the address devices reach the server at: this run's
// public host or tailnet port, else the routes the server saved, else
// the listen address. saved says the server holds it as a route.
func (s *systemSetup) deviceAddr() (addr string, saved bool) {
	if s.publicHost != "" {
		return "https://" + s.publicHost, false
	}
	if port := s.tailnet(); port != "none" {
		return "https://" + tailnetName() + portSuffix(port), false
	}
	target := adminTarget{dataDir: s.dataDir}
	if s.mode == "docker" {
		target = adminTarget{container: s.container}
		if target.container == "" {
			target.container = "wcp"
		}
	} else if target.dataDir == "" {
		target.dataDir = bareDataDir
	}
	routes := target.routes()
	for _, route := range []string{routes.Public, routes.Tailnet} {
		if route != "" {
			return route, true
		}
	}
	return "http://" + s.localAddr(), false
}

// shouldRun reports whether step runs, given --only, --skip, and whether
// --start's step has been reached.
func (s *systemSetup) shouldRun(step string, started bool) bool {
	has := func(list string) bool {
		for _, name := range stepList(list) {
			if name == step {
				return true
			}
		}
		return false
	}
	switch {
	case s.only != "":
		return has(s.only)
	case !started:
		return false
	}
	return !has(s.skip)
}

// localAddr is where the generated files tell the server to listen,
// with an empty host meaning this machine.
func (s *systemSetup) localAddr() string {
	name := "wcp-server.service"
	if s.mode == "docker" {
		name = "docker-compose.yml"
	}
	raw, _ := os.ReadFile(filepath.Join(setupDir, name))
	m := regexp.MustCompile(`-addr[", ]*([^" \n]+)`).FindSubmatch(raw)
	if m == nil {
		return "127.0.0.1:8081"
	}
	addr := string(m[1])
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	return addr
}

// removeSystemServer stops and removes the system server, with what
// setup added around it: its tailnet serve and its tunnel. Its data
// stays unless purge.
func removeSystemServer(s serverInstall, purge bool) int {
	addr := serverInstall{Addr: s.Addr}.probeURL()
	addr = strings.TrimSuffix(strings.TrimPrefix(addr, "http://"), "/")
	dataDir := s.DataDir
	if s.Runner == runnerDocker {
		args := []string{"compose", "-f", s.Compose, "down"}
		if purge {
			args = append(args, "-v")
		}
		raw, _ := os.ReadFile(s.Compose)
		if m := regexp.MustCompile(`(?m)^ *- (/[^:]*):/data$`).FindSubmatch(raw); m != nil {
			dataDir = string(m[1])
		}
		if err := runLoud("docker", args...); err != nil {
			printError(err.Error())
			return 1
		}
		printInfo("stopped and removed the server's container")
		if purge && dataDir != "" {
			os.RemoveAll(dataDir)
		}
		if purge {
			// compose down -v removed it under its project-prefixed name
			exec.Command("docker", "volume", "rm", "wcp-data").Run()
			printInfo("deleted the server's data")
		}
	} else {
		exec.Command("systemctl", "disable", "--now", "wcp-server").Run()
		os.Remove(systemUnitPath)
		exec.Command("systemctl", "daemon-reload").Run()
		printInfo("stopped and removed the wcp-server service")
		if dataDir == "" {
			dataDir = "/var/lib/wcp"
		}
		if purge {
			// DynamicUser keeps the data in /var/lib/private behind a link
			if real, err := filepath.EvalSymlinks(dataDir); err == nil {
				os.RemoveAll(real)
			}
			os.RemoveAll(dataDir)
			printInfo("deleted " + dataDir)
		}
	}
	for _, path := range []string{
		systemCopyPath, systemCopyPath + ".prev", filepath.Dir(systemCopyPath),
		filepath.Join(setupDir, "wcp-server"), filepath.Join(setupDir, ".wcp-server-tag"),
		systemConfPath, filepath.Dir(systemConfPath),
	} {
		os.Remove(path)
	}
	os.Remove("/usr/local/bin/swcp")
	stopTailnetServe(addr)
	removeTunnel()
	if !purge && dataDir != "" {
		printInfo("data kept in " + dataDir + " (wcp rm server --purge-data " +
			"deletes it)")
	}
	return 0
}

// Helpers

// unitDataDir is the data folder the generated unit hands the server.
func unitDataDir() string {
	words := unitExecStart(filepath.Join(setupDir, "wcp-server.service"))
	if len(words) > 0 {
		if _, dir, _, _ := readServeArgs(words); dir != "" {
			return dir
		}
	}
	return "/var/lib/wcp"
}

// setupClient finds the wcp client of whoever ran the setup: this wcp
// when it is not the server's copy, else theirs in ~/.local/bin or on
// PATH; "" when there is none.
func setupClient() string {
	if self, err := resolvedExecutable(); err == nil && self != systemCopyPath {
		return self
	}
	if name := os.Getenv("SUDO_USER"); name != "" {
		out, _ := exec.Command("getent", "passwd", name).Output()
		if fields := strings.Split(string(out), ":"); len(fields) > 5 {
			client := filepath.Join(fields[5], ".local", "bin", "wcp")
			if _, err := os.Stat(client); err == nil {
				return client
			}
		}
	}
	if client, err := exec.LookPath("wcp"); err == nil {
		return client
	}
	return ""
}

// stepList splits a comma-separated list of steps, reading fetch-server,
// setup.sh's name for the copy step, as copy.
func stepList(text string) []string {
	var names []string
	for _, name := range strings.Split(text, ",") {
		name = strings.TrimSpace(name)
		if name == "fetch-server" {
			name = "copy"
		}
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return []string{""}
	}
	return names
}

// knownStep reports whether name is a setup step, or empty.
func knownStep(name string) bool {
	if name == "" {
		return true
	}
	for _, step := range setupSteps {
		if step.name == name {
			return true
		}
	}
	return false
}

// runLoud runs a command with this terminal as its input and output.
func runLoud(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// askYes asks question on the terminal: true for yes or Enter, false for
// anything else, or when there is no terminal to ask on.
func askYes(question string) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer tty.Close()
	fmt.Fprint(tty, question)
	line, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return true
	}
	return false
}
