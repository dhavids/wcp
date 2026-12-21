package host

import (
	"fmt"
	"os/exec"
	"strings"
)

// applyNetworkMode resolves the dependency/binding story for one of
// the two deployment styles, returning the addr --setup should
// actually write and any extra lines to print alongside the usual
// next steps. network == "" is a no-op, for setups that don't need
// this at all.
func applyNetworkMode(network, mode, addr string) (string, []string, error) {
	switch network {
	case "":
		return addr, nil, nil
	case "tailscale":
		return tailscaleNetwork(addr)
	case "domain":
		return domainNetwork(mode, addr)
	default:
		return addr, nil, fmt.Errorf(
			"server: unknown -network %q (want tailscale or domain)", network)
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

func domainNetwork(mode, addr string) (string, []string, error) {
	if mode != "docker" {
		return addr, nil, fmt.Errorf(
			"server: -network domain needs -mode docker (bare metal isn't supported)")
	}
	newAddr, notes, err := tailscaleNetwork(addr)
	notes = append(notes,
		"this box only needs to listen on the tailnet -- public exposure happens",
		"on the VPS via deploy.sh, not here. Next: run deploy.sh on the VPS with",
		"--host-ip <this box's tailscale ip> --domain <your domain>",
	)
	return newAddr, notes, err
}

func tailscaleIP() (string, error) {
	out, err := exec.Command("tailscale", "ip", "-4").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
