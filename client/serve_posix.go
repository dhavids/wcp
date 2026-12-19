//go:build !windows

package main

// detachConsole has nothing to do outside Windows: systemd and launchd
// start the server without a terminal and collect its output.
func detachConsole(_ string) error {
	return nil
}
