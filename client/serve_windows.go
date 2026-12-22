//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	serveRunName  = "wcp-serve"
	serveTaskName = "wcp serve"
)

var procFreeConsole = syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole")

// installServeAutostart registers a scheduled task that starts `wcp
// serve` when Windows starts, as this user without storing a password,
// and starts it now through that task. It needs an administrator shell.
func installServeAutostart(execPath string, args []string, dataDir string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("this needs an administrator shell, since the server " +
			"starts with Windows — open one and run it again")
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("finding this user: %w", err)
	}
	account, domain, _, err := tokenUser.User.Sid.LookupAccount("")
	if err != nil {
		return fmt.Errorf("finding this user: %w", err)
	}
	user := domain + `\` + account
	// No time limit (the default stops tasks after 3 days), and run on
	// battery too
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$a = New-ScheduledTaskAction -Execute %s -Argument %s
$t = New-ScheduledTaskTrigger -AtStartup
$p = New-ScheduledTaskPrincipal -UserId %s -LogonType S4U -RunLevel Limited
$s = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) `+
		`-AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable
Register-ScheduledTask -TaskName %s -Action $a -Trigger $t -Principal $p `+
		`-Settings $s -Force | Out-Null`,
		psQuote(execPath), psQuote(strings.Join(quoted, " ")), psQuote(user),
		psQuote(serveTaskName))
	if err := powershell(script); err != nil {
		return fmt.Errorf("registering the start-up task: %w", err)
	}
	// Installs from before used a login entry instead
	if err := removeServeRunValue(); err != nil {
		return fmt.Errorf("removing the old login entry: %w", err)
	}
	stopServe(dataDir)
	err = powershell("Start-ScheduledTask -TaskName " + psQuote(serveTaskName))
	if err != nil {
		return fmt.Errorf("starting the start-up task: %w", err)
	}
	return nil
}

// removeServeAutostart deletes the start-up task, and the login entry
// older installs used, and stops the server.
func removeServeAutostart(dataDir string) error {
	if err := removeServeRunValue(); err != nil {
		return fmt.Errorf("removing the old login entry: %w", err)
	}
	script := fmt.Sprintf(`$t = Get-ScheduledTask -TaskName %s -ErrorAction SilentlyContinue
if ($t) { Unregister-ScheduledTask -TaskName %s -Confirm:$false -ErrorAction Stop }
exit 0`,
		psQuote(serveTaskName), psQuote(serveTaskName))
	if err := powershell(script); err != nil {
		return fmt.Errorf("removing the start-up task needs an administrator "+
			"shell: %w", err)
	}
	stopServe(dataDir)
	return nil
}

// serveAutostartNote has nothing to add on Windows.
func serveAutostartNote() string {
	return ""
}

// removeServeRunValue deletes the Run key entry older installs used.
func removeServeRunValue() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("opening the Run key: %w", err)
	}
	defer k.Close()
	if err := k.DeleteValue(serveRunName); err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("deleting %s from the Run key: %w", serveRunName, err)
	}
	return nil
}

// powershell runs script, returning its output as the error on failure.
func powershell(script string) error {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive",
		"-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return nil
}

// psQuote quotes s as a PowerShell single-quoted string.
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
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

// restartServeAutostart restarts the server the startup task runs, so it
// runs an updated binary; restarted is false when no task server is
// running. It first asks the task to start while it still runs, a no-op
// that fails only when this user may not start it, so the server is
// never left stopped.
func restartServeAutostart() (restarted bool, err error) {
	pid := taskServerPID()
	if pid == 0 {
		return false, nil
	}
	start := "Start-ScheduledTask -TaskName " + psQuote(serveTaskName)
	if powershell(start) != nil {
		return true, errors.New("this account may not restart the startup task — " +
			"the old server runs until Windows restarts, or run wcp update in an " +
			"admin shell")
	}
	terminate(pid)
	for i := 0; i < 50 && processAlive(pid); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	return true, powershell(start)
}

// taskServerPID finds the server the startup task runs, whatever data
// folder it uses, by the command line of the task's action; 0 when the
// task or its server isn't running.
func taskServerPID() int {
	script := "$t = Get-ScheduledTask -TaskName " + psQuote(serveTaskName) +
		" -ErrorAction SilentlyContinue; if ($t -and $t.State -eq 'Running') { " +
		"$exe = $t.Actions[0].Execute; Get-CimInstance Win32_Process | " +
		"Where-Object { $_.ExecutablePath -eq $exe -and $_.CommandLine -match ' serve ' } | " +
		"Select-Object -First 1 -ExpandProperty ProcessId }"
	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).Output()
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pid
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

// serveRunner is how wcp setup server -d starts the server here.
const serveRunner = runnerTask

// serveConfPath is where wcp setup server -d keeps its server.json.
func serveConfPath() (string, error) {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		return "", errors.New("ProgramData is not set")
	}
	return filepath.Join(dir, "wcp", "server.json"), nil
}

// serveCopyPath is where wcp setup server -d keeps the server's own copy
// of wcp.
func serveCopyPath() (string, error) {
	dir := os.Getenv("ProgramFiles")
	if dir == "" {
		return "", errors.New("ProgramFiles is not set")
	}
	return filepath.Join(dir, "wcp", "server", "wcp.exe"), nil
}

// oldServeServer reads a wcp setup server -d from before server.json
// from its start-up task.
func oldServeServer(conf string) (serverInstall, bool) {
	exe, args := taskAction()
	if exe == "" {
		return serverInstall{}, false
	}
	s := serverInstall{Runner: runnerTask, conf: conf, old: true}
	s.Exe, s.DataDir, s.Addr, s.Tailnet = readServeArgs(
		append([]string{exe}, splitWords(args)...))
	return s, true
}

// taskAction returns the program and arguments the start-up task runs;
// "" when there is no task.
func taskAction() (exe, args string) {
	script := "$t = Get-ScheduledTask -TaskName " + psQuote(serveTaskName) +
		" -ErrorAction SilentlyContinue; if ($t) { $t.Actions[0].Execute; " +
		"$t.Actions[0].Arguments }"
	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).Output()
	if err != nil {
		return "", ""
	}
	lines := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)
	exe = strings.TrimSpace(lines[0])
	if len(lines) == 2 {
		args = strings.TrimSpace(lines[1])
	}
	return exe, args
}

// controlServe starts, stops or restarts the start-up task's server.
func controlServe(action string) error {
	if action != "start" {
		if pid := taskServerPID(); pid != 0 {
			terminate(pid)
			for i := 0; i < 50 && processAlive(pid); i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
		if action == "stop" {
			return nil
		}
	}
	return powershell("Start-ScheduledTask -TaskName " + psQuote(serveTaskName))
}

// pointServe makes the start-up task run target, and returns how to undo
// it.
func pointServe(target string) (func(), error) {
	exe, args := taskAction()
	if exe == "" {
		return nil, errors.New("there is no start-up task")
	}
	point := func(program string) error {
		return powershell(fmt.Sprintf("$a = New-ScheduledTaskAction -Execute %s "+
			"-Argument %s; Set-ScheduledTask -TaskName %s -Action $a | Out-Null",
			psQuote(program), psQuote(args), psQuote(serveTaskName)))
	}
	if err := point(target); err != nil {
		return nil, err
	}
	return func() { point(exe) }, nil
}

// isAdmin reports whether wcp runs in an administrator shell.
func isAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}
