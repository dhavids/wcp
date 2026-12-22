package config

import "path/filepath"

// DebugUntilPath returns the file holding when debug logging stops,
// honoring $XDG_CONFIG_HOME.
func DebugUntilPath() string {
	return filepath.Join(xdgConfigHome(), "wcp", "debug-until")
}

// DebugLogPath returns the debug log's path, next to the history log.
func DebugLogPath() string {
	return filepath.Join(xdgCacheHome(), "wcp", "debug.log")
}
