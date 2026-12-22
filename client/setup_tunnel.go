package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Where a system setup's Cloudflare Tunnel lives; tunnelMark heads the
// config setup writes, so a rerun knows the file is its own to rewrite.
const (
	tunnelDir  = "/etc/cloudflared"
	tunnelUnit = "/etc/systemd/system/cloudflared.service"
	tunnelMark = "# Written by wcp's setup.sh"
)

// tailServe is the part of `tailscale serve status --json` setup reads.
type tailServe struct {
	TCP map[string]json.RawMessage
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
}

// serve has Tailscale Serve carry the tailnet port to the server.
func (s *systemSetup) serve() error {
	port := s.tailnet()
	if port == "none" {
		printInfo("serve: no tailnet port, skipping")
		return nil
	}
	err := runQuiet("tailscale", "serve", "--bg", "--https="+port, "http://"+s.localAddr())
	if err != nil {
		return err
	}
	printInfo("serve: https://" + tailnetName() + portSuffix(port) + " -> " + s.localAddr())
	return nil
}

// tunnel publishes --public-host through a Cloudflare Tunnel.
func (s *systemSetup) tunnel() error {
	switch {
	case s.publicHost == "":
		printInfo("tunnel: no --public-host, skipping")
		return nil
	case s.cfToken != "":
		return s.tunnelWithToken()
	}
	return s.tunnelWithLogin()
}

// routes tells the server its public and tailnet addresses.
func (s *systemSetup) routes() error {
	var args []string
	if s.publicHost != "" {
		args = append(args, "-public", "https://"+s.publicHost)
	}
	if port := s.tailnet(); port != "none" {
		args = append(args, "-tailnet", "https://"+tailnetName()+portSuffix(port))
	}
	if len(args) == 0 {
		printInfo("routes: no --public-host or tailnet port, skipping")
		return nil
	}
	if s.mode == "docker" {
		name := "wcp"
		raw, _ := os.ReadFile(filepath.Join(setupDir, "docker-compose.yml"))
		re := regexp.MustCompile(`(?m)^ *container_name: *(\S+)`)
		if m := re.FindSubmatch(raw); m != nil {
			name = string(m[1])
		}
		head := []string{"exec", name, "/wcp-server", "--set-routes", "-data-dir", "/data"}
		if runLoud("docker", append(head, args...)...) != nil {
			printWarn("routes: the server image is too old to record routes")
		}
		return nil
	}
	// The words before -data-dir are the command the service runs
	words := unitExecStart(filepath.Join(setupDir, "wcp-server.service"))
	cut := len(words)
	for i, word := range words {
		if word == "-data-dir" {
			cut = i
			break
		}
	}
	if cut == 0 {
		return errors.New("the unit has no command to run")
	}
	dir := unitDataDir()
	cmd := append(words[1:cut:cut], "--set-routes", "-data-dir", dir)
	if err := runLoud(words[0], append(cmd, args...)...); err != nil {
		return err
	}
	// The service reads routes.json as whoever owns its data folder
	return runQuiet("chown", "--reference="+dir, filepath.Join(dir, "routes.json"))
}

// verify checks the server answers here, on the tailnet and at
// --public-host.
func (s *systemSetup) verify() error {
	local := "http://" + s.localAddr() + "/"
	if !answers(local, 10*time.Second) {
		return errors.New("no answer at " + local)
	}
	printInfo("verify: " + local + " answers")
	if port := s.tailnet(); port != "none" {
		checkURL(http.DefaultClient, "https://"+tailnetName()+portSuffix(port)+"/", 1)
	}
	// A new tunnel name can take a moment to resolve, and a local resolver
	// may still hold the "not found" from before it existed
	if s.publicHost != "" {
		checkURL(dohClient(), "https://"+s.publicHost+"/", 12)
	}
	return nil
}

// tailnet settles the tailnet port once: the one given, none, or with
// --public-host and none given, 443 or else 8443 when this box is on a
// tailnet with HTTPS on, whichever is free or already serves wcp.
func (s *systemSetup) tailnet() string {
	if s.tailnetPort != "" {
		return s.tailnetPort
	}
	s.tailnetPort = "none"
	if s.publicHost == "" {
		return s.tailnetPort
	}
	var status struct {
		BackendState string
		CertDomains  []string
	}
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil || json.Unmarshal(out, &status) != nil ||
		status.BackendState != "Running" {
		return s.tailnetPort
	}
	if len(status.CertDomains) == 0 {
		printInfo("serve: turn on HTTPS at https://login.tailscale.com/admin/dns")
		printInfo("serve: then run the same command again to reach wcp on the tailnet")
		return s.tailnetPort
	}
	serving := tailnetServing()
	for _, port := range []string{"443", "8443"} {
		if _, used := serving.TCP[port]; !used ||
			serving.proxy(port) == "http://"+s.localAddr() {
			s.tailnetPort = port
			return port
		}
	}
	printWarn("serve: tailnet ports 443 and 8443 serve something else; skipping")
	printInfo("serve: pick a free one with --tailnet-port")
	return s.tailnetPort
}

// tunnelWithLogin runs this box's own tunnel, wcp-<box>: it logs in to
// Cloudflare once (a link to open in a browser), creates the tunnel,
// points --public-host at it and runs cloudflared as a service. A
// cloudflared that something else set up is left alone.
func (s *systemSetup) tunnelWithLogin() error {
	config := filepath.Join(tunnelDir, "config.yml")
	cert := "/root/.cloudflared/cert.pem"
	name := "wcp-" + shortHostname()
	creds := filepath.Join(tunnelDir, name+".json")
	old, err := os.ReadFile(config)
	haveConfig := err == nil
	if haveConfig && !strings.Contains(string(old), tunnelMark) {
		re := regexp.MustCompile(`(?m)hostname: *` + regexp.QuoteMeta(s.publicHost) + ` *$`)
		if re.Match(old) {
			printInfo("tunnel: this box's cloudflared already serves " + s.publicHost)
			return nil
		}
		return fmt.Errorf("this box already runs a cloudflared tunnel set up another "+
			"way (%s): add %s -> http://%s to its ingress, or rerun with --skip tunnel",
			config, s.publicHost, s.localAddr())
	}
	if _, err := os.Stat(tunnelUnit); err == nil && !haveConfig {
		return errors.New("this box runs cloudflared with a dashboard token: give " +
			"that tunnel the hostname " + s.publicHost + ", or rerun with --skip tunnel")
	}
	if err := installCloudflared(); err != nil {
		return err
	}

	os.Setenv("TUNNEL_ORIGIN_CERT", cert)
	if _, err := os.Stat(cert); err != nil {
		printInfo("tunnel: open the link below and pick the domain of " + s.publicHost)
		login := exec.Command("cloudflared", "tunnel", "login")
		login.Env = append(os.Environ(), "HOME=/root")
		login.Stdin, login.Stdout, login.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := login.Run(); err != nil {
			return fmt.Errorf("logging in to Cloudflare: %w", err)
		}
	}
	if err := os.MkdirAll(tunnelDir, 0o755); err != nil {
		return fmt.Errorf("making %s: %w", tunnelDir, err)
	}
	id := tunnelID(name)
	_, credsErr := os.Stat(creds)
	switch {
	case id == "":
		out, err := exec.Command("cloudflared", "tunnel", "create",
			"--credentials-file", creds, name).CombinedOutput()
		printPrefixed("tunnel: ", out)
		if err != nil {
			return fmt.Errorf("creating the tunnel %s: %w", name, err)
		}
		id = tunnelID(name)
	case credsErr != nil:
		// The tunnel outlived this box's copy of its credentials
		err := runQuiet("cloudflared", "tunnel", "token", "--cred-file", creds, name)
		if err != nil {
			return err
		}
	}
	if _, err := os.Stat(creds); err != nil || id == "" {
		return errors.New("could not create the tunnel " + name)
	}
	os.Chmod(creds, 0o600)

	next := fmt.Sprintf(`%s; rerunning it rewrites this file.
tunnel: %s
credentials-file: %s

ingress:
  - hostname: %s
    service: http://%s
  - service: http_status:404
`, tunnelMark, id, creds, s.publicHost, s.localAddr())
	if err := os.WriteFile(config, []byte(next), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", config, err)
	}
	printInfo("tunnel: " + s.publicHost + " -> http://" + s.localAddr() + " through " +
		name)

	route := []string{"tunnel", "route", "dns"}
	if s.overwriteDNS {
		route = append(route, "--overwrite-dns")
	}
	out, err := exec.Command("cloudflared", append(route, name, s.publicHost)...).
		CombinedOutput()
	printPrefixed("tunnel: ", out)
	if err != nil {
		printWarn("tunnel: could not add the DNS record; if " + s.publicHost +
			" already points elsewhere, rerun with --overwrite-dns")
	}

	if _, err := os.Stat(tunnelUnit); err != nil {
		if err := runLoud("cloudflared", "service", "install"); err != nil {
			return err
		}
		if err := runQuiet("systemctl", "enable", "--now", "cloudflared"); err != nil {
			return err
		}
	} else if string(old) != next ||
		exec.Command("systemctl", "is-active", "-q", "cloudflared").Run() != nil {
		if err := runQuiet("systemctl", "restart", "cloudflared"); err != nil {
			return err
		}
	}
	printInfo("tunnel: cloudflared is running")
	return nil
}

// tunnelWithToken runs cloudflared for a tunnel made in the Cloudflare
// dashboard, which keeps its hostnames there too.
func (s *systemSetup) tunnelWithToken() error {
	token := s.cfToken
	if token == "-" {
		var err error
		if token, err = readHidden("Paste the tunnel token: "); err != nil {
			return fmt.Errorf("reading the token: %w", err)
		}
	}
	if _, err := os.Stat(tunnelUnit); err == nil {
		return errors.New("this box already runs a cloudflared service; add " +
			s.publicHost + " to that tunnel instead (or drop --cloudflare-token)")
	}
	if err := installCloudflared(); err != nil {
		return err
	}
	cmd := exec.Command("cloudflared", "service", "install", token)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	// The error leaves the token out
	if err := cmd.Run(); err != nil {
		return errors.New("cloudflared service install with the token failed")
	}
	if err := runQuiet("systemctl", "enable", "--now", "cloudflared"); err != nil {
		return err
	}
	printInfo("tunnel: cloudflared is running with your tunnel's token")
	printInfo("tunnel: in the dashboard, give the tunnel the public hostname")
	printInfo("tunnel:   " + s.publicHost + " with the service http://" + s.localAddr())
	return nil
}

// Helpers

// proxy is where Tailscale Serve sends the tailnet port's requests; ""
// when it sends them nowhere.
func (t tailServe) proxy(port string) string {
	for hostPort, web := range t.Web {
		if strings.HasSuffix(hostPort, ":"+port) {
			return web.Handlers["/"].Proxy
		}
	}
	return ""
}

// tailnetServing reads what Tailscale Serve serves on this box.
func tailnetServing() tailServe {
	var serving tailServe
	out, err := exec.Command("tailscale", "serve", "status", "--json").Output()
	if err == nil {
		json.Unmarshal(out, &serving)
	}
	return serving
}

// stopTailnetServe turns off the Tailscale Serve ports that carry the
// tailnet to addr.
func stopTailnetServe(addr string) {
	serving := tailnetServing()
	for port := range serving.TCP {
		if serving.proxy(port) != "http://"+addr {
			continue
		}
		if runQuiet("tailscale", "serve", "--https="+port, "off") == nil {
			printInfo("stopped serving the tailnet port " + port)
		}
	}
}

// tailnetName is this box's name on the tailnet.
func tailnetName() string {
	var status struct{ Self struct{ DNSName string } }
	out, _ := exec.Command("tailscale", "status", "--json").Output()
	json.Unmarshal(out, &status)
	return strings.TrimSuffix(status.Self.DNSName, ".")
}

// portSuffix is :port, or nothing for 443.
func portSuffix(port string) string {
	if port == "443" {
		return ""
	}
	return ":" + port
}

// removeTunnel stops the cloudflared that setup's tunnel step set up. A
// cloudflared configured some other way is left running. The tunnel and
// its DNS record stay in the Cloudflare account, so a rebuilt box can
// take them back; it says how to delete them.
func removeTunnel() {
	config := filepath.Join(tunnelDir, "config.yml")
	raw, err := os.ReadFile(config)
	if err != nil || !strings.Contains(string(raw), tunnelMark) {
		return
	}
	publicHost := "the server"
	if m := regexp.MustCompile(`(?m)^ *- hostname: *(\S+)`).FindSubmatch(raw); m != nil {
		publicHost = string(m[1])
	}
	if runQuiet("cloudflared", "service", "uninstall") != nil {
		exec.Command("systemctl", "disable", "--now", "cloudflared").Run()
	}
	os.Remove(config)
	printInfo("stopped cloudflared and removed " + config)
	printInfo("to delete the tunnel too: sudo cloudflared tunnel delete wcp-" +
		shortHostname())
	printInfo("and remove the DNS record for " + publicHost + " in the Cloudflare " +
		"dashboard")
}

// installCloudflared installs Cloudflare's cloudflared package, unless
// this box has it.
func installCloudflared() error {
	if _, err := exec.LookPath("cloudflared"); err == nil {
		return nil
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return errors.New("no cloudflared package for " + runtime.GOARCH)
	}
	printInfo("tunnel: installing cloudflared")
	resp, err := http.Get("https://github.com/cloudflare/cloudflared/releases/latest/" +
		"download/cloudflared-linux-" + runtime.GOARCH + ".deb")
	if err != nil {
		return fmt.Errorf("downloading cloudflared: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading cloudflared: %s", resp.Status)
	}
	deb, err := os.CreateTemp("", "cloudflared-*.deb")
	if err != nil {
		return fmt.Errorf("saving cloudflared: %w", err)
	}
	defer os.Remove(deb.Name())
	_, err = io.Copy(deb, resp.Body)
	deb.Close()
	if err != nil {
		return fmt.Errorf("saving cloudflared: %w", err)
	}
	// apt's own user reads the package; apt-get, unlike dpkg, waits for the lock
	os.Chmod(deb.Name(), 0o644)
	return runQuiet("apt-get", "-o", "DPkg::Lock::Timeout=600", "install", "-y", "-q",
		deb.Name())
}

// tunnelID is the id of the tunnel called name, or "".
func tunnelID(name string) string {
	out, _ := exec.Command("cloudflared", "tunnel", "list").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) > 1 && fields[1] == name {
			return fields[0]
		}
	}
	return ""
}

// shortHostname is this machine's name up to its first dot.
func shortHostname() string {
	name, _ := os.Hostname()
	short, _, _ := strings.Cut(name, ".")
	return short
}

// printPrefixed prints a command's output line by line, after prefix.
func printPrefixed(prefix string, out []byte) {
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			printInfo(prefix + line)
		}
	}
}

// checkURL reports whether url answers 200 through client, trying up to
// tries times 5s apart.
func checkURL(client *http.Client, url string, tries int) {
	got := "no answer"
	for i := 0; i < tries; i++ {
		if i > 0 {
			time.Sleep(5 * time.Second)
		}
		resp, err := client.Get(url)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			printInfo("verify: " + url + " answers")
			return
		}
		got = resp.Status
	}
	printWarn("verify: " + url + " gave " + got)
}

// dohClient is an http client that looks names up with 1.1.1.1's DNS
// over HTTPS rather than this machine's resolver.
func dohClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		name, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ip, err := lookupDoH(ctx, name)
		if err != nil {
			return nil, err
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DialContext: dial},
	}
}

// lookupDoH returns an IPv4 address of name from 1.1.1.1's DNS over
// HTTPS.
func lookupDoH(ctx context.Context, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://1.1.1.1/dns-query?type=A&name="+url.QueryEscape(name), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("looking up %s: %w", name, err)
	}
	defer resp.Body.Close()
	var reply struct {
		Answer []struct {
			Type int
			Data string
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return "", fmt.Errorf("looking up %s: %w", name, err)
	}
	for _, answer := range reply.Answer {
		if answer.Type == 1 {
			return answer.Data, nil
		}
	}
	return "", errors.New("no address for " + name)
}

// readHidden reads a line from the terminal without showing it.
func readHidden(prompt string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer tty.Close()
	fmt.Fprint(tty, prompt)
	stty := func(arg string) {
		cmd := exec.Command("stty", arg)
		cmd.Stdin = tty
		cmd.Run()
	}
	stty("-echo")
	defer stty("echo")
	line, err := bufio.NewReader(tty).ReadString('\n')
	fmt.Fprintln(tty)
	return strings.TrimSpace(line), err
}
