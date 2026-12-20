package clipboard

import (
	"os/exec"
	"syscall"
)

// createNoWindow keeps a console tool from opening a window when wcp runs
// without one, as the hotkey daemon does.
const createNoWindow = 0x08000000

// command builds a tool run that never opens a console window.
func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true, CreationFlags: createNoWindow,
	}
	return cmd
}
