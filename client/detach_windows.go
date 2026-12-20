package main

import (
	"os/exec"
	"syscall"
)

// detachedProcess and createNoWindow start a process with no console.
const (
	detachedProcess = 0x00000008
	createNoWindow  = 0x08000000
)

// detach makes cmd outlive this process without opening a window.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true, CreationFlags: detachedProcess | createNoWindow,
	}
}
