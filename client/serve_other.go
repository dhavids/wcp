//go:build !linux && !windows && !darwin

package main

import "errors"

var errNoServeAutostart = errors.New(
	"autostart is not supported on this system — run wcp serve in a terminal",
)

func installServeAutostart(_ string, _ []string, _ string) error {
	return errNoServeAutostart
}

func removeServeAutostart(_ string) error {
	return errNoServeAutostart
}

func restartServeAutostart() (bool, error) {
	return false, nil
}

func serveAutostartNote() string {
	return ""
}
