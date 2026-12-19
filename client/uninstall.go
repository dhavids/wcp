package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// doUninstall removes the installed wcp binary and its wcpc/wcpp/wcpv
// aliases — the reverse of install.sh/install.ps1. No separate
// uninstall script is needed: unlike installing, uninstalling never
// needs network access, and the binary doing the removing is already
// right there on PATH.
func doUninstall() int {
	installed, err := exec.LookPath("wcp")
	if err != nil {
		printError("wcp is not on PATH — nothing to uninstall")
		return 1
	}
	installedReal, err := filepath.EvalSymlinks(installed)
	if err != nil {
		printError(err.Error())
		return 1
	}
	installDir := filepath.Dir(installedReal)

	if runtime.GOOS == "windows" {
		// Windows refuses to delete a running executable — removing
		// wcp.exe out from under this very process would fail.
		printInfo(fmt.Sprintf("close this terminal, then delete %s", installDir))
		return 0
	}

	for _, name := range append([]string{"wcp"}, aliasNames...) {
		path := filepath.Join(installDir, name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			printWarn(fmt.Sprintf("could not remove %s: %s", path, err))
		}
	}
	printInfo("uninstalled from " + installDir)
	return 0
}
