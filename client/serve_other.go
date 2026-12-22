//go:build !linux && !windows && !darwin

package main

import "errors"

var errNoServeAutostart = errors.New(
	"autostart is not supported on this system - run wcp setup server in a terminal",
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

const serveRunner = ""

func serveConfPath() (string, error) {
	return "", errNoServeAutostart
}

func serveCopyPath() (string, error) {
	return "", errNoServeAutostart
}

func oldServeServer(_ string) (serverInstall, bool) {
	return serverInstall{}, false
}

func controlServe(_ string) error {
	return errNoServeAutostart
}

func pointServe(_ string) (func(), error) {
	return nil, errNoServeAutostart
}
