//go:build !windows

package clipboard

import "os/exec"

// command builds a tool run; only Windows needs anything extra.
func command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}
