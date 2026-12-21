package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/config"
	"wcp/utils/rtlog"
)

const (
	// tailnetSeenTime is how long a device trusts a tailnet probe that
	// answered, and tailnetMissedTime one that didn't.
	tailnetSeenTime   = time.Minute
	tailnetMissedTime = 3 * time.Minute

	// publicUploadLimit is the largest upload body the public route
	// takes: Cloudflare refuses requests over 100 MiB.
	publicUploadLimit = 100<<20 - 1<<20
)

// resolveWcpHost picks the address to send requests to: --host wins;
// else the tailnet route when it answers, the public route when it
// doesn't, or the stored host when the server gave no routes.
func resolveWcpHost(f *Flags) (string, error) {
	stored, err := storedWcpHost(f)
	if err != nil || f.Host != "" {
		return stored, err
	}
	routes := config.ReadStoredRoutes()
	switch {
	case routes.Tailnet != "" && tailnetAnswers(routes.Tailnet):
		return routes.Tailnet, nil
	case routes.Public != "":
		return routes.Public, nil
	}
	return stored, nil
}

// publicWcpHost is the address to put in codes and links meant for
// others: the public route when there is one, else the stored host.
func publicWcpHost(f *Flags) string {
	stored, _ := storedWcpHost(f)
	if f.Host != "" {
		return stored
	}
	if public := config.ReadStoredRoutes().Public; public != "" {
		return public
	}
	return stored
}

// onPublicRoute reports whether host is the public route of a server
// that also has a tailnet one, so large uploads must wait for it.
func onPublicRoute(host string) (tailnet string, public bool) {
	routes := config.ReadStoredRoutes()
	if routes.Tailnet == "" || host == routes.Tailnet {
		return "", false
	}
	return routes.Tailnet, true
}

// refreshRoutes asks the active server for its routes and stores them,
// keeping the old ones when it can't be asked.
func refreshRoutes(host, user, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	routes, err := backend.FetchWcpHostRoutes(ctx, host, user, token)
	if err != nil {
		return
	}
	if routes != config.ReadStoredRoutes() {
		os.Remove(config.RouteCachePath())
	}
	config.WriteStoredRoutes(routes)
}

// routeName says which of the active server's routes host is, for
// wcp hosts: "tailnet", "public" or "".
func routeName(host string) string {
	routes := config.ReadStoredRoutes()
	switch host {
	case "":
		return ""
	case routes.Tailnet:
		return "tailnet"
	case routes.Public:
		return "public"
	}
	return ""
}

// Helpers

// storedWcpHost is the host a login was made with: --host, else the
// stored default (`wcp set host <url>`), else an error.
func storedWcpHost(f *Flags) (string, error) {
	if f.Host != "" {
		return f.Host, nil
	}
	stored, err := config.ReadStoredHost()
	if err != nil {
		return "", err
	}
	if stored == "" {
		return "", errNoHost
	}
	return stored, nil
}

// tailnetAnswers reports whether the tailnet route answers, probing
// it at most once a minute (or every 3 minutes while it doesn't).
func tailnetAnswers(tailnet string) bool {
	path := config.RouteCachePath()
	fields := strings.Fields(readFirstLine(path))
	if len(fields) == 3 && fields[0] == tailnet {
		seen := fields[1] == "yes"
		at, _ := strconv.ParseInt(fields[2], 10, 64)
		keep := tailnetMissedTime
		if seen {
			keep = tailnetSeenTime
		}
		if time.Since(time.Unix(at, 0)) < keep {
			rtlog.Debug("route.tailnet", "answers", seen, "cached", true)
			return seen
		}
	}
	start := time.Now()
	seen := backend.Reachable(tailnet)
	rtlog.Debug("route.tailnet", "answers", seen, "cached", false, "ms", rtlog.Ms(start))
	word := "no"
	if seen {
		word = "yes"
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	line := tailnet + " " + word + " " + strconv.FormatInt(time.Now().Unix(), 10)
	os.WriteFile(path, []byte(line+"\n"), 0o600)
	return seen
}

func readFirstLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(data), "\n")
	return line
}
