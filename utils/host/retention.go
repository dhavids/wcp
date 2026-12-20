package host

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultRetention is the temp-index window used until `server
	// --set-retention` writes an override.
	defaultRetention = 24 * time.Hour

	maxRetentionDays = 365
)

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
// backs `server --set-retention`.
func writeRetention(dataDir string, window time.Duration) error {
	path := retentionPath(dataDir)
	if err := os.WriteFile(path, []byte(window.String()), 0o600); err != nil {
		return fmt.Errorf("server: writing retention: %w", err)
	}
	return nil
}

// parseRetention reads a retention given as days ("7" or "7d") or as a
// duration ("36h"), rounded up to whole days.
func parseRetention(text string) (time.Duration, error) {
	text = strings.TrimSpace(strings.ToLower(text))
	days, err := strconv.Atoi(strings.TrimSuffix(text, "d"))
	if err != nil {
		window, durErr := time.ParseDuration(text)
		if durErr != nil {
			return 0, fmt.Errorf("server: %q is not a number of days", text)
		}
		days = int((window + 24*time.Hour - 1) / (24 * time.Hour))
	}
	if days < 1 || days > maxRetentionDays {
		return 0, fmt.Errorf(
			"server: retention must be 1 to %d days", maxRetentionDays,
		)
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

// dayWord formats a count of days, e.g. "1 day" or "7 days".
func dayWord(days int) string {
	if days == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", days)
}
