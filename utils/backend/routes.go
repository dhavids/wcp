package backend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"wcp/utils/config"
)

// ProbeTime caps how long a device waits to see if the tailnet route
// answers before it uses the public one.
const ProbeTime = 1500 * time.Millisecond

// Public functions

// FetchWcpHostRoutes asks host for the addresses devices can reach it
// at. A server too old to know them gives empty routes, not an error.
func FetchWcpHostRoutes(
	ctx context.Context, host, user, token string,
) (config.Routes, error) {
	var routes config.Routes
	url := strings.TrimSuffix(host, "/") + "/" + user + "/routes"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return routes, err
	}
	setToken(req, token)

	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return routes, requestError("wcp-host routes request", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return routes, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return routes, requestError("wcp-host routes reply", err)
	}
	// An older server may answer with something that isn't routes
	json.Unmarshal(raw, &routes)
	return routes, nil
}

// Reachable reports whether host answers within ProbeTime.
func Reachable(host string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), ProbeTime)
	defer cancel()
	url := strings.TrimSuffix(host, "/") + "/favicon.ico"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	resp, err := client(ProbeTime).Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}
