package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"wcp/utils/clipboard"
	"wcp/utils/config"
	"wcp/utils/hotkey"
	"wcp/utils/rtlog"
)

// Three hotkey actions: "copy" copies the selection and pushes the
// clipboard to the buffer (wcpc), "clip" pushes the clipboard as it is,
// and "paste" pulls the buffer onto the clipboard (wcpp). One daemon
// registers every action that is on; "all" names the three at once.
const (
	actionCopy  = "copy"
	actionClip  = "clip"
	actionPaste = "paste"
	actionAll   = "all"
)

// healGap is how long maybeHealHotkeyDaemon waits between attempts to
// start a daemon that isn't running.
const healGap = 10 * time.Minute

// hotkeyActions lists every action, in the order wcp get hotkey shows.
var hotkeyActions = []string{actionCopy, actionClip, actionPaste}

// isHotkeyDaemon is true for the whole lifetime of a process started
// with --hotkey-daemon, so entryPoint() can tell a hotkey-triggered
// wcpc/wcpp call apart from a normal CLI invocation.
var isHotkeyDaemon bool

func entryPoint() string {
	if isHotkeyDaemon {
		return "hotkey"
	}
	return "cli"
}

// errNotSupported is a small shared helper so each platform's "this
// isn't implemented here" error reads the same way everywhere.
func errNotSupported(reason string) error {
	return errors.New(reason)
}

// maybeHealHotkeyDaemon restarts the hotkey daemon if some action is
// supposed to be enabled but the daemon process isn't actually
// running (crashed, killed, autostart didn't fire after a reboot,
// ...). Called from every ordinary wcp/wcpc/wcpp/wcpv invocation, so
// `wcp set hotkey <action> off` is the only way to stop it for good —
// anything else just gets it going again next time wcp runs. It tries
// at most once every healGap, so a daemon that can't start (blocked by
// antivirus, say) doesn't slow every command, and says why once.
func maybeHealHotkeyDaemon() {
	combos, err := enabledCombos()
	if err != nil || len(combos) == 0 {
		return
	}
	if daemonRunning() {
		return
	}
	// wcp stop client keeps it stopped until the next login
	if _, err := os.Stat(hotkeyStoppedPath()); err == nil {
		return
	}
	info, err := os.Stat(hotkeyHealPath())
	if err == nil && time.Since(info.ModTime()) < healGap {
		return
	}
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	why := ""
	if err := startDaemonBackground(exePath); err != nil {
		why = err.Error()
	}
	before, _ := os.ReadFile(hotkeyHealPath())
	os.MkdirAll(hotkeyStateDir(), 0o700)
	os.WriteFile(hotkeyHealPath(), []byte(why), 0o600)
	if why != "" && why != string(before) {
		printWarn("the hotkey daemon could not start: " + why + " — wcp tries " +
			"again every 10 minutes; wcp set hotkey all off stops it")
	}
}

// daemonRunning reports whether the pid recorded by the last
// startDaemonBackground call is still alive.
func daemonRunning() bool {
	data, err := os.ReadFile(hotkeyPidPath())
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return false
	}
	return processAlive(pid)
}

// runHotkeyVerb handles `wcp get/set/clear hotkey`.
func runHotkeyVerb(verb string, rest []string) int {
	switch verb {
	case "set":
		return runSetHotkey(rest)
	case "get":
		if len(rest) > 0 {
			printError("get hotkey takes no arguments")
			return 1
		}
		return doGetHotkey()
	default:
		if len(rest) > 0 {
			printError("clear hotkey takes no arguments")
			return 1
		}
		return doClearHotkey()
	}
}

// runHotkeyDaemonMode is the daemon's own entry point, reached via the
// hidden --hotkey-daemon flag that installAutostart/startDaemonBackground
// launch the binary with. Redirects this process's own stdout/stderr to
// a log file first, since it normally runs with nothing attached.
func runHotkeyDaemonMode() int {
	isHotkeyDaemon = true
	dropConsole()
	flags := os.O_APPEND | os.O_CREATE | os.O_WRONLY
	if f, err := os.OpenFile(hotkeyLogPath(), flags, 0o600); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
	// Record this daemon however it was started, and end any earlier stop
	os.MkdirAll(hotkeyStateDir(), 0o700)
	os.WriteFile(hotkeyPidPath(), []byte(strconv.Itoa(os.Getpid())), 0o600)
	os.Remove(hotkeyStoppedPath())

	combos, err := enabledCombos()
	if err != nil {
		printError("hotkey daemon: " + err.Error())
		return 1
	}
	if len(combos) == 0 {
		printError("hotkey daemon: no action is enabled, exiting")
		return 1
	}

	printInfo("hotkey daemon started: " + describeCombos(combos))
	err = runHotkeyDaemon(combos, func(action string) {
		cmd := "hotkey-" + action
		rc := rtlog.Track(entryPoint(), cmd, nil, func() int {
			switch action {
			case actionCopy:
				simulateCopyAndWait()
				return runWcpc(nil)
			case actionClip:
				return runWcpc(nil)
			default:
				return runWcpp(nil)
			}
		})
		if rc != 0 {
			reason := lastErrorMsg
			printError(fmt.Sprintf("hotkey trigger (%s): failed, rc=%d", action, rc))
			// No terminal to show this to — leave the failure on the
			// clipboard itself (the one channel guaranteed to exist),
			// instead of silently leaving whatever was there before.
			clipboard.Copy(fmt.Sprintf("wcp: %s", reason))
		} else {
			printInfo(fmt.Sprintf("hotkey trigger (%s): succeeded", action))
		}
	})
	if err != nil {
		printError("hotkey daemon: " + err.Error())
		return 1
	}
	return 0
}

// Helpers

// simulateCopyAndWait synthesizes a Ctrl+C (via the platform's
// simulateCopy) so the "copy" hotkey uploads the user's current
// selection, not just whatever was already on the clipboard, then
// polls briefly for the clipboard to actually change. If simulateCopy
// isn't supported on this platform, or nothing changes within the
// deadline (nothing was selected, or it didn't reach the focused
// window), it simply returns — the caller then uploads whatever's on
// the clipboard regardless, same as before this feature existed.
func simulateCopyAndWait() {
	start := time.Now()
	before, _ := clipboard.Paste()
	if !simulateCopy() {
		rtlog.Debug("hotkey.copy_keys", "ms", rtlog.Ms(start), "sent", false)
		return
	}

	polls := 0
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		polls++
		after, err := clipboard.Paste()
		if err == nil && after != before {
			rtlog.Debug("hotkey.copy_keys", "ms", rtlog.Ms(start), "polls", polls,
				"changed", true)
			return
		}
	}
	rtlog.Debug("hotkey.copy_keys", "ms", rtlog.Ms(start), "polls", polls,
		"changed", false)
}

func runSetHotkey(rest []string) int {
	if len(rest) < 2 {
		printError("set hotkey needs an action and on/off, e.g. wcp set hotkey copy on")
		return 1
	}
	action := rest[0]
	if action != actionAll && !slices.Contains(hotkeyActions, action) {
		printError(fmt.Sprintf(
			"set hotkey's action must be copy, clip, paste or all, got %q", action,
		))
		return 1
	}

	switch rest[1] {
	case "on":
		if len(rest) > 3 {
			printError("set hotkey <action> on takes at most one combo argument")
			return 1
		}
		combo := ""
		if len(rest) == 3 {
			if action == actionAll {
				printError("set hotkey all on takes no combo; set each action's own")
				return 1
			}
			combo = rest[2]
		}
		return doSetHotkeyOn(action, combo)
	case "off":
		if len(rest) > 2 {
			printError("set hotkey <action> off takes no arguments")
			return 1
		}
		return doSetHotkeyOff(action)
	default:
		printError("set hotkey needs on or off, e.g. wcp set hotkey copy on ctrl+shift+c")
		return 1
	}
}

// doSetHotkeyOn turns on action (or every action, for "all") with
// comboArg, else its stored combo, else its default. It checks the
// result against the actions already on before writing anything, so a
// clash leaves the old state as it was.
func doSetHotkeyOn(action, comboArg string) int {
	if ok, reason := platformSupported(); !ok {
		printError("hotkey daemon not supported here: " + reason)
		return 1
	}
	actions := namedActions(action)

	combos, err := enabledCombos()
	if err != nil {
		printError(err.Error())
		return 1
	}
	for _, a := range actions {
		combo, err := hotkeyCombo(a, comboArg)
		if err != nil {
			printError(err.Error())
			return 1
		}
		combos[a] = combo
	}
	if err := comboClash(combos); err != nil {
		printError(err.Error())
		return 1
	}

	var shown []string
	for _, a := range actions {
		combo := combos[a].String()
		if err := config.WriteHotkeyCombo(a, combo); err != nil {
			printError(err.Error())
			return 1
		}
		if err := config.SetHotkeyEnabled(a, true); err != nil {
			printError(err.Error())
			return 1
		}
		shown = append(shown, fmt.Sprintf("%s on (%s)", a, combo))
	}

	if err := restartDaemonForCurrentState(); err != nil {
		printError("hotkey: " + err.Error())
		return 1
	}

	printInfo("hotkey " + strings.Join(shown, ", "))
	if slices.Contains(actions, actionPaste) {
		warnIfNoHost()
	}
	return 0
}

// warnIfNoHost is a non-blocking heads-up for `set hotkey paste on`:
// unlike copy (wcpc, works against any backend), paste (wcpp) only
// works against a self-hosted backend with a user+key configured —
// enabling the hotkey without one is still allowed (it's fine to set
// up ahead of time), but it would otherwise fail silently until then.
func warnIfNoHost() {
	user, _ := config.ReadStoredUser()
	key, _ := config.ReadStoredKey()
	if user == "" || key == "" {
		printWarn("paste needs a configured user+key against a self-hosted backend " +
			"(wcp set user/key) — " +
			"the hotkey is on, but wcpp will fail until then")
	}
}

func doSetHotkeyOff(action string) int {
	for _, a := range namedActions(action) {
		if err := config.SetHotkeyEnabled(a, false); err != nil {
			printError(err.Error())
			return 1
		}
	}
	if err := restartDaemonForCurrentState(); err != nil {
		printError("hotkey: " + err.Error())
		return 1
	}
	printInfo("hotkey " + action + " off")
	return 0
}

func doGetHotkey() int {
	for _, action := range hotkeyActions {
		on, err := config.IsHotkeyEnabled(action)
		if err != nil {
			printError(err.Error())
			return 1
		}
		comboStr, err := config.ReadHotkeyCombo(action)
		if err != nil {
			printError(err.Error())
			return 1
		}
		if comboStr == "" {
			comboStr = defaultComboFor(action)
		}
		state := "off"
		if on {
			state = "on"
		}
		fmt.Printf("%s: %s (%s)\n", action, state, comboStr)
	}
	return 0
}

func doClearHotkey() int {
	for _, action := range hotkeyActions {
		if err := config.DeleteHotkeyCombo(action); err != nil {
			printError(err.Error())
			return 1
		}
	}
	printInfo(fmt.Sprintf(
		"hotkey combos reset to default (copy=%s, clip=%s, paste=%s)",
		hotkey.DefaultCombo, hotkey.DefaultClipCombo, hotkey.DefaultPasteCombo,
	))
	return 0
}

func defaultComboFor(action string) string {
	switch action {
	case actionPaste:
		return hotkey.DefaultPasteCombo
	case actionClip:
		return hotkey.DefaultClipCombo
	}
	return hotkey.DefaultCombo
}

// namedActions expands "all" to every action.
func namedActions(action string) []string {
	if action == actionAll {
		return hotkeyActions
	}
	return []string{action}
}

// hotkeyCombo resolves action's combo: comboArg when given, else the
// stored one, else the action's default.
func hotkeyCombo(action, comboArg string) (hotkey.Combo, error) {
	comboStr := comboArg
	if comboStr == "" {
		stored, err := config.ReadHotkeyCombo(action)
		if err != nil {
			return hotkey.Combo{}, err
		}
		comboStr = stored
	}
	if comboStr == "" {
		comboStr = defaultComboFor(action)
	}
	return hotkey.ParseCombo(comboStr)
}

// comboClash reports two actions that would share one combo.
func comboClash(combos map[string]hotkey.Combo) error {
	seen := map[string]string{}
	for _, action := range hotkeyActions {
		combo, ok := combos[action]
		if !ok {
			continue
		}
		if other, taken := seen[combo.String()]; taken {
			return fmt.Errorf("%s and %s would both use %q — pick a different combo",
				other, action, combo.String())
		}
		seen[combo.String()] = action
	}
	return nil
}

// enabledCombos resolves every currently-enabled action to its parsed
// combo — what the daemon should register on startup.
func enabledCombos() (map[string]hotkey.Combo, error) {
	result := map[string]hotkey.Combo{}
	for _, action := range hotkeyActions {
		on, err := config.IsHotkeyEnabled(action)
		if err != nil {
			return nil, err
		}
		if !on {
			continue
		}
		combo, err := hotkeyCombo(action, "")
		if err != nil {
			return nil, err
		}
		result[action] = combo
	}
	return result, nil
}

func describeCombos(combos map[string]hotkey.Combo) string {
	var parts []string
	for action, combo := range combos {
		parts = append(parts, action+"="+combo.String())
	}
	return strings.Join(parts, ", ")
}

// restartDaemonForCurrentState stops whatever daemon is running and,
// if any action is still enabled, starts a fresh one so it picks up
// the latest combo set; installs/removes autostart to match.
func restartDaemonForCurrentState() error {
	stopRunningDaemon()
	os.Remove(hotkeyHealPath())

	combos, err := enabledCombos()
	if err != nil {
		return err
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}

	if len(combos) == 0 {
		return removeAutostart()
	}
	if err := installAutostart(exePath); err != nil {
		return fmt.Errorf("installing autostart: %w", err)
	}
	if err := startDaemonBackground(exePath); err != nil {
		return fmt.Errorf("starting daemon: %w", err)
	}
	return nil
}

// hotkeyStateDir is where the daemon's own pidfile/log live — the same
// directory the stored combo/key/user files already use.
func hotkeyStateDir() string {
	return filepath.Dir(config.HotkeyComboPath(actionCopy))
}

func hotkeyPidPath() string {
	return filepath.Join(hotkeyStateDir(), "hotkey.pid")
}

func hotkeyLogPath() string {
	return filepath.Join(hotkeyStateDir(), "hotkey.log")
}

// hotkeyHealPath records when maybeHealHotkeyDaemon last started the
// daemon, holding why it failed if it did.
func hotkeyHealPath() string {
	return filepath.Join(hotkeyStateDir(), "hotkey.heal")
}

// hotkeyStoppedPath marks the daemon as stopped by wcp stop client.
func hotkeyStoppedPath() string {
	return filepath.Join(hotkeyStateDir(), "hotkey.stopped")
}

// startDaemonBackground launches the daemon from exePath detached from
// this process, recording its pid so stopRunningDaemon can find it
// later. On Windows it runs from the windowless copy, so it opens no
// terminal and outlives the one it was started from.
func startDaemonBackground(exePath string) error {
	exe, err := daemonExe(exePath)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "--hotkey-daemon")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := os.MkdirAll(hotkeyStateDir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(hotkeyPidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
}

// stopRunningDaemon best-effort stops whatever pid was last recorded;
// errors are swallowed since "nothing was running" is a normal case,
// not a failure of set hotkey off.
func stopRunningDaemon() {
	data, err := os.ReadFile(hotkeyPidPath())
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
		terminate(pid)
	}
	os.Remove(hotkeyPidPath())
}
