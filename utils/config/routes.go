package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Routes are the active server's addresses as it reported them: the
// public one and the one on the tailnet, either of which may be "".
type Routes struct {
	Public  string `json:"public,omitempty"`
	Tailnet string `json:"tailnet,omitempty"`
}

// Public functions

// RoutesPath returns the stored routes file path, honoring
// $XDG_CONFIG_HOME.
func RoutesPath() string {
	return filepath.Join(xdgConfigHome(), "wcp", "routes")
}

// ReadStoredRoutes returns the active server's stored routes, empty
// when none are stored.
func ReadStoredRoutes() Routes {
	var routes Routes
	data, err := os.ReadFile(RoutesPath())
	if err == nil {
		json.Unmarshal(data, &routes)
	}
	return routes
}

// WriteStoredRoutes stores routes for the active server, removing the
// file when both are empty.
func WriteStoredRoutes(routes Routes) error {
	if routes == (Routes{}) {
		return DeleteStoredRoutes()
	}
	data, err := json.Marshal(routes)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	path := RoutesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("config: writing stored routes: %w", err)
	}
	return nil
}

// DeleteStoredRoutes removes the stored routes, if any.
func DeleteStoredRoutes() error {
	err := os.Remove(RoutesPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// RouteCachePath returns the file that remembers, for a few minutes,
// whether the tailnet route answered, honoring $XDG_CACHE_HOME.
func RouteCachePath() string {
	return filepath.Join(xdgCacheHome(), "wcp", "route")
}
