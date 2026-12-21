//go:build !windows

package clipboard

// copyText, pasteText, pasteImageWindows and copyImageWindows use the
// Windows API; elsewhere the clipboard goes through the desktop's tools.

func copyText(text string) error {
	return ErrNoTool
}

func pasteText() (string, error) {
	return "", ErrNoTool
}

func pasteImageWindows() ([]byte, error) {
	return nil, ErrNoTool
}

func copyImageWindows(png []byte) error {
	return ErrNoTool
}
