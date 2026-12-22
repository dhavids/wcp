package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderSystemdUnit(t *testing.T) {
	unit := renderSystemdUnit("/usr/local/bin/server", "/var/lib/wcp", ":8081")
	want := "ExecStart=/usr/local/bin/server -data-dir /var/lib/wcp -addr :8081"
	if !contains(unit, want) {
		t.Fatalf("expected unit to contain %q, got:\n%s", want, unit)
	}
}

func TestRenderComposeFile(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081", "", "")
	for _, want := range []string{
		"container_name: wcp",
		`["-data-dir", "/data", "-addr", ":8081"]`,
		"wcp-data:/data",
		"network_mode: host",
	} {
		if !contains(compose, want) {
			t.Fatalf("expected compose file to contain %q, got:\n%s", want, compose)
		}
	}
}

func TestRenderComposeFileListensOnBindIP(t *testing.T) {
	compose := renderComposeFile("wcp", "100.64.0.5:8081", "", "")
	for _, want := range []string{"network_mode: host", `"-addr", "100.64.0.5:8081"`} {
		if !contains(compose, want) {
			t.Fatalf("expected compose file to contain %q, got:\n%s", want, compose)
		}
	}
}

func TestRenderComposeFileMountsHostDir(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081", "", "/srv/wcp-data")
	if !contains(compose, "- /srv/wcp-data:/data") || contains(compose, "wcp-data:\n") {
		t.Fatalf("expected a host folder mount and no named volume, got:\n%s", compose)
	}
}

func TestRenderComposeFilePullsReleaseImage(t *testing.T) {
	compose := renderComposeFile("wcp", ":8081", "ghcr.io/dhavids/wcp-server:v1.0.0", "")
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

func TestWriteInstallFilesBare(t *testing.T) {
	dir := t.TempDir()
	_, err := WriteInstallFiles(dir, InstallFiles{
		Mode: "bare", Exe: "/opt/wcp/bin/wcp", DataDir: filepath.Join(dir, "data"),
		Addr: "127.0.0.1:8081",
	})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(filepath.Join(dir, "wcp-server.service"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "/opt/wcp/bin/wcp --server") {
		t.Errorf("the unit does not run wcp --server:\n%s", unit)
	}
}
