package main

import (
	"os"
	"path/filepath"
	"syscall"
	"time"

	"wcp/utils/host"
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

// stopServer stops the wcp serve server holding this machine's data.
func stopServer() int {
	dataDir, err := hostDataDir()
	if err != nil {
		printError(err.Error())
		return 1
	}
	_, info := host.DataDirInUse(dataDir)
	pid := host.ServerPID(dataDir)
	if pid == 0 {
		printInfo("no wcp server is running on this machine")
		return 0
	}
	terminate(pid)
	for i := 0; i < 50 && host.ServerPID(dataDir) != 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if host.ServerPID(dataDir) != 0 {
		printError("the wcp server did not stop (" + info + ")")
		return 1
	}
	os.Remove(filepath.Join(dataDir, "serve.pid"))
	printInfo("stopped the wcp server (" + info + ") — it starts again when the " +
		"machine restarts if installed, or with wcp serve")
	return 0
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
		"or with wcp set hotkey copy|paste on")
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
