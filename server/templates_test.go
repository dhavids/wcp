package main

import "testing"

func TestRenderSystemdUnit(t *testing.T) {
	unit := renderSystemdUnit("/usr/local/bin/server", "/var/lib/wcp", ":8081")
	want := "ExecStart=/usr/local/bin/server -data-dir /var/lib/wcp -addr :8081"
	if !contains(unit, want) {
		t.Fatalf("expected unit to contain %q, got:\n%s", want, unit)
	}
}

func TestRenderComposeFile(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081")
	for _, want := range []string{
		"container_name: wcp",
		`["-data-dir", "/data", "-addr", ":8081"]`,
		"wcp-data:/data",
	} {
		if !contains(compose, want) {
			t.Fatalf("expected compose file to contain %q, got:\n%s", want, compose)
		}
	}
}

func TestRenderSwcpBareMetalCallsBinaryDirectly(t *testing.T) {
	swcp := renderSwcpBareMetal("/usr/local/bin/server", "/var/lib/wcp")
	if contains(swcp, "docker exec") {
		t.Fatalf("bare metal swcp should never shell into docker, got:\n%s", swcp)
	}
	if !contains(swcp, `exec "/usr/local/bin/server" -data-dir "/var/lib/wcp" "$@"`) {
		t.Fatalf("expected a direct exec of the binary, got:\n%s", swcp)
	}
}

func TestRenderSwcpDockerUsesDockerExec(t *testing.T) {
	swcp := renderSwcpDocker("wcp")
	if !contains(swcp, `exec docker exec "wcp" /wcp-server "$@"`) {
		t.Fatalf("expected a docker exec dispatch, got:\n%s", swcp)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && indexOf(s, substr) >= 0
}

func indexOf(s, substr string) int {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
