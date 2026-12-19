package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// doUpdate has two shapes. Run from a local repo clone (the dev
// workflow: cd wcp-repo && git pull && ./wcp --update), it copies
// this just-built binary over the installed one. Run as the
// installed binary itself — the normal end-user case, with no repo
// in sight — it self-updates from the latest GitHub release instead,
// the same shape install.sh/install.ps1 use.
func doUpdate() int {
	srcPath, err := resolvedExecutable()
	if err != nil {
		printError(err.Error())
		return 1
	}

	installed, err := exec.LookPath("wcp")
	if err != nil {
		printError("wcp is not on your PATH yet — install it first")
		return 1
	}
	installedReal, err := filepath.EvalSymlinks(installed)
	if err != nil {
		printError(err.Error())
		return 1
	}

	if installedReal == srcPath {
		return selfUpdateFromRelease(installedReal)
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
	return 0
}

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

func copyExecutable(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o755)
}
