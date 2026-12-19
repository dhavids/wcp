package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// defaultRetention is the temp-index window used until `server
// --set-retention` writes an override.
const defaultRetention = 24 * time.Hour

func retentionPath(dataDir string) string {
	return filepath.Join(dataDir, "retention")
}

// readRetention returns the server-wide temp-index retention window —
// one setting for every user on this host, not per-user.
func readRetention(dataDir string) (time.Duration, error) {
	data, err := os.ReadFile(retentionPath(dataDir))
	if os.IsNotExist(err) {
		return defaultRetention, nil
	}
	if err != nil {
		return 0, fmt.Errorf("server: reading retention: %w", err)
	}
	window, err := time.ParseDuration(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("server: parsing stored retention: %w", err)
	}
	return window, nil
}

// writeRetention stores window as the server-wide retention setting —
// backs `server --set-retention`, which `swcp set-retention` forwards
// into.
func writeRetention(dataDir string, window time.Duration) error {
	path := retentionPath(dataDir)
	if err := os.WriteFile(path, []byte(window.String()), 0o600); err != nil {
		return fmt.Errorf("server: writing retention: %w", err)
	}
	return nil
}
