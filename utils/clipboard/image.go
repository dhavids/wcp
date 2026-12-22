package clipboard

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// pngType is the clipboard type the Linux tools use for images.
const pngType = "image/png"

// macPNG matches the hex AppleScript prints for PNG clipboard data.
var macPNG = regexp.MustCompile(`«data PNGf([0-9A-Fa-f]+)»`)

// Public functions

// PasteImage returns the clipboard's image as PNG, or nil when it holds
// none.
func PasteImage() ([]byte, error) {
	start := time.Now()
	png, err := pasteImage()
	debugStep("clipboard.paste_image", start, len(png), err)
	return png, err
}

// CopyImage puts png on the clipboard as an image.
func CopyImage(png []byte) error {
	start := time.Now()
	err := copyImage(png)
	debugStep("clipboard.copy_image", start, len(png), err)
	return err
}

// Helpers

// pasteImage reads the clipboard's image with this system's tool.
func pasteImage() ([]byte, error) {
	switch {
	case runtime.GOOS == "windows":
		return pasteImageWindows()
	case runtime.GOOS == "darwin":
		out, err := command("osascript", "-e",
			"get the clipboard as «class PNGf»").Output()
		match := macPNG.FindSubmatch(out)
		if err != nil || match == nil {
			return nil, nil
		}
		return hex.DecodeString(string(match[1]))
	case hasDisplay("WAYLAND_DISPLAY") && hasTool("wl-paste"):
		return pasteTyped("wl-paste", []string{"--list-types"},
			[]string{"--type", pngType})
	case hasDisplay("DISPLAY") && hasTool("xclip"):
		base := []string{"-selection", "clipboard", "-o", "-t"}
		return pasteTyped("xclip", append(base, "TARGETS"), append(base, pngType))
	}
	return nil, ErrNoTool
}

// copyImage writes png to the clipboard with this system's tool.
func copyImage(png []byte) error {
	switch {
	case runtime.GOOS == "windows":
		return copyImageWindows(png)
	case runtime.GOOS == "darwin":
		return copyImageMac(png)
	case hasDisplay("WAYLAND_DISPLAY") && hasTool("wl-copy"):
		cmd := command("wl-copy", "--type", pngType)
		cmd.Stdin = bytes.NewReader(png)
		return cmd.Run()
	case hasDisplay("DISPLAY") && hasTool("xclip"):
		cmd := command("xclip", "-selection", "clipboard", "-t", pngType, "-i")
		cmd.Stdin = bytes.NewReader(png)
		return cmd.Run()
	}
	return ErrNoTool
}

// pasteTyped reads the image/png entry when the clipboard's type list,
// from listArgs, offers one.
func pasteTyped(tool string, listArgs, readArgs []string) ([]byte, error) {
	types, err := command(tool, listArgs...).Output()
	if err != nil || !strings.Contains(string(types), pngType) {
		return nil, nil
	}
	return command(tool, readArgs...).Output()
}

// copyImageMac hands AppleScript the image through a temporary file,
// which is how it reads binary data.
func copyImageMac(png []byte) error {
	tmp, err := os.CreateTemp("", "wcp-clip-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(png); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	path, err := filepath.Abs(tmp.Name())
	if err != nil {
		return err
	}
	if strings.ContainsAny(path, `"\`) {
		return errors.New("clipboard: temporary path can't be passed to osascript")
	}
	return command("osascript", "-e",
		`set the clipboard to (read (POSIX file "`+path+`") as «class PNGf»)`).Run()
}
