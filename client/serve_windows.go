//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const serveRunName = "wcp-serve"

var procFreeConsole = syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole")

// installServeAutostart adds `wcp serve` to the user's Run key, so it
// starts at every login, and starts it now without a window.
func installServeAutostart(execPath string, args []string, dataDir string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	line := fmt.Sprintf(`"%s" %s`, execPath, strings.Join(args, " "))
	if err := k.SetStringValue(serveRunName, line); err != nil {
		return err
	}

	stopServe(dataDir)
	cmd := exec.Command(execPath, args...)
	// Leave the caller's job (an SSH session's, say) so closing it
	// doesn't stop the server; retry without that if the job forbids it
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_BREAKAWAY_FROM_JOB,
	}
	if err := cmd.Start(); err != nil {
		cmd = exec.Command(execPath, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
		return cmd.Start()
	}
	return nil
}

// removeServeAutostart deletes the Run key entry and stops the server.
func removeServeAutostart(dataDir string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(serveRunName); err != nil && err != registry.ErrNotExist {
		return err
	}
	stopServe(dataDir)
	return nil
}

// serveAutostartNote has nothing to add on Windows.
func serveAutostartNote() string {
	return ""
}

// detachConsole drops the console a login-started process gets, logs to
// serve.log in dataDir, and records the pid so --uninstall can stop it.
func detachConsole(dataDir string) error {
	procFreeConsole.Call()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	logFile, err := os.OpenFile(
		filepath.Join(dataDir, "serve.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644,
	)
	if err != nil {
		return err
	}
	log.SetOutput(logFile)
	pid := []byte(strconv.Itoa(os.Getpid()))
	return os.WriteFile(filepath.Join(dataDir, "serve.pid"), pid, 0o644)
}

// stopServe ends a background server started earlier, if one is running.
func stopServe(dataDir string) {
	pidPath := filepath.Join(dataDir, "serve.pid")
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
	}
	os.Remove(pidPath)
}
