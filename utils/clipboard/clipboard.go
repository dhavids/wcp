// Package clipboard reads and writes the OS clipboard by shelling out to
// the same tools the bash/PowerShell clients already document —
// pbcopy/pbpaste, wl-copy/wl-paste, xclip, xsel, and Get-Clipboard on
// Windows — rather than a cgo clipboard binding. Windows copies text
// through its own API.
package clipboard

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"time"

	"wcp/utils/rtlog"
)

// ErrNoTool means no usable clipboard tool was found for this session —
// e.g. an SSH session with no display, or none of the optional tools
// installed.
var ErrNoTool = errors.New("clipboard: no usable clipboard tool found")

// Public functions

// Copy writes text to the OS clipboard.
func Copy(text string) error {
	start := time.Now()
	var err error
	if runtime.GOOS == "windows" {
		err = copyText(text)
	} else {
		err = copyPOSIX(text)
	}
	debugStep("clipboard.copy", start, len(text), err)
	return err
}

// Paste returns the OS clipboard's current contents.
func Paste() (string, error) {
	start := time.Now()
	var text string
	var err error
	if runtime.GOOS == "windows" {
		text, err = runCapture(
			"powershell", []string{"-NoProfile", "-Command",
				"[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false; " +
					"Get-Clipboard -Raw"},
		)
	} else {
		text, err = pastePOSIX()
	}
	debugStep("clipboard.paste", start, len(text), err)
	return text, err
}

// Hint says how to make the clipboard reachable in this session, for an
// error message when it could not be used.
func Hint() string {
	if runtime.GOOS == "windows" {
		return "run it in a window on the Windows desktop, not over SSH"
	}
	if hasDisplay("WAYLAND_DISPLAY") {
		return "install wl-clipboard"
	}
	if hasDisplay("DISPLAY") {
		return "install xclip"
	}
	return "this session has no display"
}

// Helpers

// debugStep logs one clipboard step's time and size, never its text.
func debugStep(step string, start time.Time, size int, err error) {
	fields := []any{"ms", rtlog.Ms(start), "bytes", size}
	if err != nil {
		fields = append(fields, "error", err.Error())
	}
	rtlog.Debug(step, fields...)
}

func copyPOSIX(text string) error {
	if hasTool("pbcopy") {
		return runPipe("pbcopy", nil, text)
	}
	if hasDisplay("WAYLAND_DISPLAY") && hasTool("wl-copy") {
		return runPipe("wl-copy", nil, text)
	}
	if hasDisplay("DISPLAY") && hasTool("xclip") {
		return runPipe("xclip", []string{"-selection", "clipboard"}, text)
	}
	if hasDisplay("DISPLAY") && hasTool("xsel") {
		return runPipe("xsel", []string{"--clipboard", "--input"}, text)
	}
	return ErrNoTool
}

func pastePOSIX() (string, error) {
	if hasTool("pbpaste") {
		return runCapture("pbpaste", nil)
	}
	if hasDisplay("WAYLAND_DISPLAY") && hasTool("wl-paste") {
		return runCapture("wl-paste", []string{"--no-newline"})
	}
	if hasDisplay("DISPLAY") && hasTool("xclip") {
		return runCapture("xclip", []string{"-selection", "clipboard", "-o"})
	}
	if hasDisplay("DISPLAY") && hasTool("xsel") {
		return runCapture("xsel", []string{"--clipboard", "--output"})
	}
	return "", ErrNoTool
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func hasDisplay(envVar string) bool {
	return os.Getenv(envVar) != ""
}

func runPipe(name string, args []string, text string) error {
	cmd := command(name, args...)
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}

func runCapture(name string, args []string) (string, error) {
	cmd := command(name, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
