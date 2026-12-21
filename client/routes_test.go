package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"wcp/utils/config"
)

func TestResolveWcpHostPrefersTheTailnetWhenItAnswers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	tailnet := httptest.NewServer(http.NotFoundHandler())
	defer tailnet.Close()

	config.WriteStoredHost("https://stored.example.com")
	config.WriteStoredRoutes(config.Routes{
		Public: "https://public.example.com", Tailnet: tailnet.URL,
	})
	if got, _ := resolveWcpHost(&Flags{}); got != tailnet.URL {
		t.Fatalf("tailnet up: got %q", got)
	}
	if got := publicWcpHost(&Flags{}); got != "https://public.example.com" {
		t.Fatalf("public host: got %q", got)
	}

	tailnet.Close()
	os.Remove(config.RouteCachePath())
	if got, _ := resolveWcpHost(&Flags{}); got != "https://public.example.com" {
		t.Fatalf("tailnet down: got %q", got)
	}
	if got, _ := resolveWcpHost(&Flags{Host: "https://flag.example.com"}); got !=
		"https://flag.example.com" {
		t.Fatalf("--host: got %q", got)
	}
}
