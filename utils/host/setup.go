package host

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultContainer = "wcp"
	// containerUser is the uid and gid the image runs as (see
	// dockerfileTemplate), which must own a mounted data folder
	containerUser = 1000
	releaseImage  = "ghcr.io/dhavids/wcp-server"
)

// InstallFiles says which install files WriteInstallFiles writes.
type InstallFiles struct {
	// Mode is bare (a systemd unit) or docker (compose, and a
	// Dockerfile when there is no release image to pull)
	Mode string
	// Exe is the wcp the systemd unit runs, as Exe --server
	Exe string
	// DataDir is the data folder; for docker it is a host folder to
	// mount, and "" means a named volume
	DataDir   string
	Addr      string
	Container string
	// Network tailscale binds a port-only Addr to this box's tailnet IP
	Network string
	Build   bool
	// Version names the release image docker pulls
	Version string
}

// Public functions

// WriteInstallFiles writes the systemd unit, or the Docker files, into
// dir, and returns notes worth showing (the tailnet IP it bound to, or
// why it could not).
func WriteInstallFiles(dir string, files InstallFiles) ([]string, error) {
	addr := files.Addr
	if addr == "" {
		addr = ":8081"
	}
	addr, notes, err := applyNetworkMode(files.Network, files.Mode, addr)
	if err != nil {
		return nil, err
	}
	switch files.Mode {
	case "bare":
		dataDir := files.DataDir
		if dataDir == "" {
			dataDir = defaultDataDir
		}
		return notes, writeUnit(dir, files.Exe, dataDir, addr)
	case "docker":
		// A dev build has no published image to pull
		image := ""
		if !files.Build && files.Version != "dev" {
			image = releaseImage + ":" + files.Version
		}
		container := files.Container
		if container == "" {
			container = defaultContainer
		}
		return notes, writeDocker(dir, addr, container, image, files.DataDir)
	default:
		return nil, fmt.Errorf("unknown install mode %q (want bare or docker)",
			files.Mode)
	}
}

// Helpers

// writeUnit writes wcp-server.service, which runs exe --server.
func writeUnit(dir, exe, dataDir, addr string) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	unit := renderSystemdUnit(exe+" --server", dataDir, addr)
	path := filepath.Join(dir, "wcp-server.service")
	if err := os.WriteFile(path, []byte(unit), 0o644); err != nil {
		return err
	}
	fmt.Printf("generate: wrote %s\n", path)
	return nil
}

// writeDocker writes docker-compose.yml, and a Dockerfile when there is
// no release image to pull. hostDir, when set, is mounted as the data
// folder and handed to the image's user.
func writeDocker(dir, addr, container, image, hostDir string) error {
	if hostDir != "" {
		if err := os.MkdirAll(hostDir, 0o700); err != nil {
			return err
		}
		if os.Geteuid() == 0 {
			if err := os.Chown(hostDir, containerUser, containerUser); err != nil {
				return err
			}
		}
	}
	var written []string
	if image == "" {
		path := filepath.Join(dir, "Dockerfile")
		if err := os.WriteFile(path, []byte(dockerfileTemplate), 0o644); err != nil {
			return err
		}
		written = append(written, path)
	}
	path := filepath.Join(dir, "docker-compose.yml")
	compose := renderComposeFile(container, addr, image, hostDir)
	if err := os.WriteFile(path, []byte(compose), 0o644); err != nil {
		return err
	}
	written = append(written, path)
	fmt.Printf("generate: wrote %s\n", strings.Join(written, ", "))
	return nil
}
