package host

import "testing"

func TestRenderSystemdUnit(t *testing.T) {
	unit := renderSystemdUnit("/usr/local/bin/server", "/var/lib/wcp", ":8081")
	want := "ExecStart=/usr/local/bin/server -data-dir /var/lib/wcp -addr :8081"
	if !contains(unit, want) {
		t.Fatalf("expected unit to contain %q, got:\n%s", want, unit)
	}
}

func TestRenderComposeFile(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081", "")
	for _, want := range []string{
		"container_name: wcp",
		`["-data-dir", "/data", "-addr", ":8081"]`,
		"wcp-data:/data",
		`- "8081:8081"`,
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
	want := `"/usr/local/bin/server" "$cmd" -data-dir "/var/lib/wcp" "$@"`
	if !contains(swcp, want) {
		t.Fatalf("expected a direct exec of the binary, got:\n%s", swcp)
	}
}

func TestRenderSwcpDockerUsesDockerExec(t *testing.T) {
	swcp := renderSwcpDocker("wcp")
	want := `exec docker exec "wcp" /wcp-server "$cmd" -data-dir /data "$@"`
	if !contains(swcp, want) {
		t.Fatalf("expected a docker exec dispatch, got:\n%s", swcp)
	}
}

func TestRenderComposeFilePublishesOnBindIP(t *testing.T) {
	compose := renderComposeFile("wcp", "100.64.0.5:8081", "")
	for _, want := range []string{`- "100.64.0.5:8081:8081"`, `"-addr", ":8081"`} {
		if !contains(compose, want) {
			t.Fatalf("expected compose file to contain %q, got:\n%s", want, compose)
		}
	}
}

func TestRenderComposeFilePullsReleaseImage(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081", "ghcr.io/dhavids/wcp-server:v1.0.0")
	if !contains(compose, "image: ghcr.io/dhavids/wcp-server:v1.0.0") ||
		contains(compose, "build: .") {
		t.Fatalf("expected an image line and no build line, got:\n%s", compose)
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
