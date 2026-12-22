package host

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	setupUnitPath    = "./wcp-server.service"
	setupComposePath = "./docker-compose.yml"
	setupDockerfile  = "./Dockerfile"
	defaultContainer = "wcp"
	// containerUser is the uid and gid the image runs as (see
	// dockerfileTemplate), which must own a mounted data folder
	containerUser = 1000
	releaseImage  = "ghcr.io/dhavids/wcp-server"
)

// setupFlagSet builds `--setup`'s flags — shared with helpText.
func setupFlagSet() (
	fs *flag.FlagSet, mode, dataDir, addr, container, network *string,
	build *bool,
) {
	fs = flag.NewFlagSet("server --setup", flag.ContinueOnError)
	mode = fs.String("mode", "", "install mode: bare or docker (prompted if omitted)")
	dataDir = fs.String("data-dir", defaultDataDir,
		"data directory; in docker mode a host folder to mount, instead of a volume")
	addr = fs.String("addr", ":8081", "address to listen on")
	container = fs.String("container", defaultContainer, "docker mode: container name")
	network = fs.String("network", "",
		"deployment style: tailscale (bind to this box's tailnet IP)")
	build = fs.Bool("build", false,
		"docker mode: build the image from source instead of pulling the release image")
	return fs, mode, dataDir, addr, container, network, build
}

// runSetup backs `server --setup` — the interactive installer that
// picks bare metal or Docker, then writes out whichever files that
// mode needs. It never starts a service or a container itself; it
// only generates files and prints the exact commands to run next, so
// nothing privileged happens without the person explicitly running
// it themselves.
func runSetup(args []string) int {
	fs, mode, dataDir, addr, container, network, build := setupFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}

	chosen := *mode
	if chosen == "" {
		var err error
		chosen, err = promptMode(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}

	resolvedAddr, notes, err := applyNetworkMode(*network, chosen, *addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	var code int
	switch chosen {
	case "bare":
		code = setupBareMetal(*dataDir, resolvedAddr)
	case "docker":
		// A dev build has no published image to pull
		image := ""
		if !*build && version != "dev" {
			image = releaseImage + ":" + version
		}
		// A host folder only when asked for, so the sync can copy it
		hostDir := ""
		fs.Visit(func(fl *flag.Flag) {
			if fl.Name == "data-dir" {
				hostDir = *dataDir
			}
		})
		code = setupDocker(resolvedAddr, *container, image, hostDir)
	default:
		fmt.Fprintf(
			os.Stderr, "server: unknown install mode %q (want bare/docker)\n", chosen,
		)
		return 1
	}
	if code == 0 && len(notes) > 0 {
		fmt.Println()
		for _, n := range notes {
			fmt.Println(n)
		}
	}
	return code
}

// Helpers

func promptMode(in io.Reader) (string, error) {
	fmt.Print("Install mode? [bare/docker]: ")
	scanner := bufio.NewScanner(in)
	if !scanner.Scan() {
		return "", fmt.Errorf("server: no install mode given")
	}
	return strings.TrimSpace(strings.ToLower(scanner.Text())), nil
}

// ServerArgs are the words after the program that make it run as the
// server, written into the systemd unit setup generates.
var ServerArgs []string

// setupScriptEnv is set by setup.sh, which starts the server and adds the
// tunnel itself, so the steps to do that by hand would only mislead.
const setupScriptEnv = "WCP_SETUP_SH"

func setupBareMetal(dataDir, addr string) int {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	execPath, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	command := strings.Join(append([]string{execPath}, ServerArgs...), " ")
	unit := renderSystemdUnit(command, dataDir, addr)
	if err := os.WriteFile(setupUnitPath, []byte(unit), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("bare metal setup written: %s\n", setupUnitPath)
	if os.Getenv(setupScriptEnv) != "" {
		return 0
	}
	fmt.Println("\nNext steps:")
	fmt.Printf("  sudo cp %s /etc/systemd/system/\n", setupUnitPath)
	fmt.Println("  sudo systemctl daemon-reload")
	fmt.Println("  sudo systemctl enable --now wcp-server")
	printAdminSteps(true)
	return 0
}

func setupDocker(addr, container, image, hostDir string) int {
	if hostDir != "" {
		if err := os.MkdirAll(hostDir, 0o700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if os.Geteuid() == 0 {
			if err := os.Chown(hostDir, containerUser, containerUser); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}
	written := []string{setupComposePath}
	if image == "" {
		err := os.WriteFile(setupDockerfile, []byte(dockerfileTemplate), 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		written = append([]string{setupDockerfile}, written...)
	}
	compose := renderComposeFile(container, addr, image, hostDir)
	if err := os.WriteFile(setupComposePath, []byte(compose), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("docker setup written: %s\n", strings.Join(written, ", "))
	if os.Getenv(setupScriptEnv) != "" {
		return 0
	}
	fmt.Println("\nNext steps:")
	if image == "" {
		fmt.Println("  docker compose up -d --build")
	} else {
		fmt.Println("  docker compose pull && docker compose up -d")
	}
	printAdminSteps(false)
	return 0
}

// printAdminSteps prints how to add users once the server runs: the
// wcp client on this machine finds the install by itself.
func printAdminSteps(sudo bool) {
	wcp := "wcp"
	if sudo {
		wcp = `sudo "$(command -v wcp)"`
	}
	fmt.Println()
	fmt.Println("Then add users with the wcp client on this machine:")
	fmt.Println("  curl -fsSL https://raw.githubusercontent.com/dhavids/wcp/dev/" +
		"install.sh | bash")
	fmt.Printf("  %s add user alice --host <address devices use>\n", wcp)
	fmt.Printf("  %s list users\n", wcp)
}
