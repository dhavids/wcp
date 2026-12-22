//go:build !windows

package main

import "os"

// detachConsole has nothing to do outside Windows: systemd and launchd
// start the server without a terminal and collect its output.
func detachConsole(_ string) error {
	return nil
}

// isAdmin reports whether wcp runs as root.
func isAdmin() bool {
	return os.Geteuid() == 0
}
