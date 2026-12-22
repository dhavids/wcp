package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// doUpdate has two shapes. Run from a local repo clone (the dev
// workflow: cd wcp-repo && git pull && ./wcp --update), it copies
// this just-built binary over the installed one. Run as the
// installed binary itself — the normal end-user case, with no repo
// in sight — it self-updates from the latest GitHub release instead,
// the same shape install.sh/install.ps1 use.
func doUpdate(beta bool) int {
	srcPath, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}

	installed, err := installedWcp(srcPath)
	if err != nil {
		printError(err.Error())
		return 1
	}
	installedReal, err := filepath.EvalSymlinks(installed)
	if err != nil {
		printError(err.Error())
		return 1
	}

	// Clear the .exe a previous Windows update had to leave while it ran
	os.Remove(installedReal + ".old")

	if installedReal == srcPath {
		return selfUpdateFromRelease(installedReal, beta)
	}

	same, err := filesEqual(srcPath, installedReal)
	if err != nil {
		printError(err.Error())
		return 1
	}
	if same {
		printInfo("already up to date: " + installedReal)
		return 0
	}

	if err := copyExecutable(srcPath, installedReal); err != nil {
		printError(err.Error())
		return 1
	}
	refreshAliases(filepath.Dir(installedReal))
	printInfo("updated: " + installedReal)
	restartAfterUpdate(installedReal)
	return 0
}

// installedWcp finds the installed wcp: the one on PATH, else this
// binary itself when it is an installed copy rather than a build in a
// source checkout. A shell that skips the login profile, such as a
// command run over ssh, may not have the install folder on PATH.
func installedWcp(self string) (string, error) {
	if found, err := exec.LookPath("wcp"); err == nil {
		return found, nil
	}
	name := filepath.Base(self)
	_, err := os.Stat(filepath.Join(filepath.Dir(self), "go.mod"))
	if (name == "wcp" || name == "wcp.exe") && errors.Is(err, os.ErrNotExist) {
		return self, nil
	}
	return "", errors.New("wcp is not installed yet — install it first")
}

// restartAfterUpdate restarts what still runs the old binary: the hotkey
// daemon, and a server installed before servers kept their own copy.
// A server with its own copy keeps running it, and is named.
func restartAfterUpdate(exePath string) {
	if daemonRunning() {
		stopRunningDaemon()
		if err := startDaemonBackground(exePath); err != nil {
			printWarn("could not restart the hotkey daemon: " + err.Error() +
				" — it starts with the next wcp command")
		} else {
			printInfo("restarted the hotkey daemon")
		}
	}
	s, ok := pickServer()
	if !ok || s.Runner == runnerSystemd || s.Runner == runnerDocker {
		if ok {
			printInfo(serverCopyNote)
		}
		return
	}
	if real, err := filepath.EvalSymlinks(s.Exe); err != nil || real != exePath {
		printInfo(serverCopyNote)
		return
	}
	restarted, err := restartServeAutostart()
	switch {
	case err != nil:
		printWarn("the server still runs the old version: " + err.Error())
	case restarted:
		printInfo("restarted the wcp server — wcp update server gives it its " +
			"own copy, so updating wcp leaves it be")
	}
}

// serverCopyNote tells someone who updated wcp how to move a server that
// keeps its own copy.
const serverCopyNote = "the server keeps its own copy — wcp update server " +
	"moves it to the new wcp (wcp update server beta for a test build)"

// Helpers

func resolvedExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("could not locate the running binary: %w", err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("could not resolve %s: %w", path, err)
	}
	return real, nil
}

func filesEqual(a, b string) (bool, error) {
	da, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(da, db), nil
}

// copyExecutable replaces dst with src's bytes by writing a sibling file
// and renaming it into place, which also works while dst is running.
func copyExecutable(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("reading %s: %w", src, err)
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return fmt.Errorf("writing %s: %w", tmp, err)
	}

	// Windows can't replace a running .exe, but can move it aside
	old := dst + ".old"
	if runtime.GOOS == "windows" {
		os.Remove(old)
		err := os.Rename(dst, old)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			os.Remove(tmp)
			return fmt.Errorf("moving %s aside: %w", dst, err)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		if runtime.GOOS == "windows" {
			os.Rename(old, dst)
		}
		return fmt.Errorf("replacing %s: %w", dst, err)
	}
	// Fails for the running .exe; the next update removes that one
	if runtime.GOOS == "windows" {
		os.Remove(old)
	}
	return nil
}
