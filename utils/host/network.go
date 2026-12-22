package host

import (
	"fmt"
	"os/exec"
	"strings"
)

// applyNetworkMode returns the address the install files should name
// for network, and notes worth showing. network "" keeps addr.
func applyNetworkMode(network, mode, addr string) (string, []string, error) {
	switch network {
	case "":
		return addr, nil, nil
	case "tailscale":
		return tailscaleNetwork(addr)
	default:
		return addr, nil, fmt.Errorf(
			"server: unknown -network %q (want tailscale)", network)
	}
}

// Helpers

func tailscaleNetwork(addr string) (string, []string, error) {
	var notes []string
	if _, err := exec.LookPath("tailscale"); err != nil {
		notes = append(notes,
			"tailscale not found -- install it: "+
				"curl -fsSL https://tailscale.com/install.sh | sh")
		return addr, notes, nil
	}

	ip, err := tailscaleIP()
	if err != nil || ip == "" {
		notes = append(
			notes, "tailscale is installed but not connected -- run: tailscale up",
		)
		return addr, notes, nil
	}

	port := strings.TrimPrefix(addr, ":")
	newAddr := addr
	if strings.HasPrefix(addr, ":") {
		newAddr = ip + ":" + port
	}
	notes = append(notes, fmt.Sprintf("binding to tailnet IP %s", ip))
	return newAddr, notes, nil
}

func tailscaleIP() (string, error) {
	out, err := exec.Command("tailscale", "ip", "-4").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
