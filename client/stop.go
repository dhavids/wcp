package main

import (
	"os"
	"syscall"
)

// runStop handles `wcp stop [server|client]`: it stops this machine's
// wcp server, its hotkey daemon, or with no argument both. Either
// starts again at the next login, or when started by hand.
func runStop(args []string) int {
	which := ""
	if len(args) == 1 {
		which = args[0]
	}
	if len(args) > 1 || (which != "" && which != "server" && which != "client") {
		printError("usage: wcp stop [server|client]")
		return 2
	}
	code := 0
	if which != "client" {
		code = max(code, stopServer())
	}
	if which != "server" {
		code = max(code, stopClient())
	}
	return code
}

// Helpers

// stopServer stops this machine's installed server, or one wcp serve
// runs in a terminal.
func stopServer() int {
	return runServer("stop", nil)
}

// stopClient stops the hotkey daemon and keeps it stopped until the next
// login or until a hotkey is turned on again.
func stopClient() int {
	if !daemonRunning() {
		printInfo("the hotkey daemon is not running")
		return 0
	}
	stopRunningDaemon()
	if err := os.WriteFile(hotkeyStoppedPath(), nil, 0o600); err != nil {
		printError("could not record the stop: " + err.Error())
		return 1
	}
	printInfo("stopped the hotkey daemon — it starts again at your next login, " +
		"or with wcp set hotkey all on")
	return 0
}

// terminate asks pid to exit, and kills it where asking isn't possible.
func terminate(pid int) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if proc.Signal(syscall.SIGTERM) != nil {
		proc.Kill()
	}
}
