package host

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Routes are the addresses devices can reach this server at: the
// public one, through a tunnel, and the one on the tailnet.
type Routes struct {
	Public  string `json:"public,omitempty"`
	Tailnet string `json:"tailnet,omitempty"`
}

// routesRoutes adds the route that tells a signed-in device the
// server's addresses.
func (a *api) routesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{user}/routes", a.handleRoutes)
}

// handleRoutes replies with the server's addresses as JSON, empty when
// none were recorded.
func (a *api) handleRoutes(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r, r.PathValue("user")) {
		return
	}
	routes, err := readRoutes(a.dataDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, routes)
}

// setRoutesFlagSet builds `--set-routes`'s flags, shared with helpText.
func setRoutesFlagSet() (fs *flag.FlagSet, dataDir, public, tailnet *string) {
	fs = flag.NewFlagSet("server --set-routes", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	public = fs.String("public", "", "the public https address, or none to clear it")
	tailnet = fs.String("tailnet", "", "the tailnet https address, or none to clear it")
	return fs, dataDir, public, tailnet
}

// runSetRoutes backs `server --set-routes`: it records the addresses
// given and prints both.
func runSetRoutes(args []string) int {
	fs, dataDir, public, tailnet := setRoutesFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}
	routes, err := readRoutes(*dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, pair := range []struct{ given, stored *string }{
		{public, &routes.Public}, {tailnet, &routes.Tailnet},
	} {
		switch value := strings.TrimSpace(*pair.given); {
		case value == "":
		case value == "none":
			*pair.stored = ""
		default:
			address, err := routeAddress(value)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			*pair.stored = address
		}
	}
	if *public != "" || *tailnet != "" {
		if err := writeRoutes(*dataDir, routes); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	fmt.Printf("public:  %s\ntailnet: %s\n", orNone(routes.Public), orNone(routes.Tailnet))
	return 0
}

// ReadRoutes returns the public and tailnet addresses saved in dataDir,
// empty when none are set.
func ReadRoutes(dataDir string) (Routes, error) {
	return readRoutes(dataDir)
}

// Helpers

func routesPath(dataDir string) string {
	return filepath.Join(dataDir, "routes.json")
}

func readRoutes(dataDir string) (Routes, error) {
	var routes Routes
	data, err := os.ReadFile(routesPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return routes, nil
	}
	if err != nil {
		return routes, fmt.Errorf("server: reading routes: %w", err)
	}
	if err := json.Unmarshal(data, &routes); err != nil {
		return routes, fmt.Errorf("server: parsing routes: %w", err)
	}
	return routes, nil
}

func writeRoutes(dataDir string, routes Routes) error {
	data, err := json.Marshal(routes)
	if err != nil {
		return fmt.Errorf("server: %w", err)
	}
	if err := os.WriteFile(routesPath(dataDir), data, 0o600); err != nil {
		return fmt.Errorf("server: writing routes: %w", err)
	}
	return nil
}

// routeAddress checks value is an http(s) address with a host and
// returns it without a trailing slash.
func routeAddress(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("server: %q is not an http(s) address", value)
	}
	return strings.TrimSuffix(value, "/"), nil
}

func orNone(value string) string {
	if value == "" {
		return "(none)"
	}
	return value
}
