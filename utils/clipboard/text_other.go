//go:build !windows

package clipboard

// copyText is Windows' API copy; elsewhere Copy uses the desktop's tools.
func copyText(text string) error {
	return ErrNoTool
}
