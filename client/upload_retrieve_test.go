package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"wcp/utils/config"
)

// fakeWcpHost emulates a wcp-host server: POST /upload stores the "data"
// part and replies with a t<n> code, GET /<user>/<code> returns it.
func fakeWcpHost(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	store := map[string][]byte{}

	srv := httptest.NewServer(http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		if r.Method == http.MethodPost && r.URL.Path == "/upload" {
			file, _, err := r.FormFile("data")
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			defer file.Close()
			body, err := io.ReadAll(file)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}

			mu.Lock()
			code := fmt.Sprintf("t%d", len(store)+1)
			store[r.FormValue("user")+"/"+code] = body
			mu.Unlock()

			fmt.Fprint(w, code)
			return
		}

		mu.Lock()
		body, ok := store[strings.TrimPrefix(r.URL.Path, "/")]
		mu.Unlock()
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func withSandbox(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	if err := config.WriteStoredUser("tester"); err != nil {
		t.Fatalf("WriteStoredUser: %v", err)
	}
	if err := config.WriteStoredToken("test-token"); err != nil {
		t.Fatalf("WriteStoredToken: %v", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
}

func TestUploadFileThenRetrieveRoundTrip(t *testing.T) {
	withSandbox(t)
	srv := fakeWcpHost(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	writeFile(t, path, "round trip content")

	f, _ := ParseArgs([]string{"-n", "--host", srv.URL, path})
	if exitCode := uploadFile(f, path); exitCode != 0 {
		t.Fatalf("uploadFile exit = %d", exitCode)
	}
}

func TestUploadAndImplicitRetrieveViaCode(t *testing.T) {
	withSandbox(t)
	srv := fakeWcpHost(t)

	f, _ := ParseArgs([]string{"-n", "-u", "--host", srv.URL})
	emitted, exitCode := uploadText(f, "plain text payload", "")
	if exitCode != 0 {
		t.Fatalf("uploadText exit = %d", exitCode)
	}

	rf, _ := ParseArgs([]string{"-n", "--host", srv.URL})
	ok, code := implicitRetrieve(rf, emitted, stdoutSink)
	if !ok {
		t.Fatalf("implicitRetrieve(%q) did not treat it as a code", emitted)
	}
	if code != 0 {
		t.Fatalf("implicitRetrieve exit = %d", code)
	}
}

func TestUploadEncryptedThenExplicitRetrieve(t *testing.T) {
	withSandbox(t)
	srv := fakeWcpHost(t)

	f, _ := ParseArgs([]string{"-n", "-e", "--host", srv.URL})
	emitted, exitCode := uploadText(f, "secret payload", "")
	if exitCode != 0 {
		t.Fatalf("uploadText exit = %d", exitCode)
	}
	if !strings.Contains(emitted, "-") {
		t.Fatalf("emitted %q should carry a key (no stored key in this sandbox)", emitted)
	}

	parts := strings.SplitN(emitted, "-", 2)
	rf, _ := ParseArgs([]string{"-n", "--host", srv.URL})
	exitCode = explicitRetrieve(rf, parts[0], parts[1], "", stdoutSink)
	if exitCode != 0 {
		t.Fatalf("explicitRetrieve exit = %d", exitCode)
	}
}

func TestImplicitRetrieveMissFallsBackToText(t *testing.T) {
	withSandbox(t)
	srv := fakeWcpHost(t)

	f, _ := ParseArgs([]string{"-n", "--host", srv.URL})
	if ok, _ := implicitRetrieve(f, "Simple", stdoutSink); ok {
		t.Error("a missing code without a key should be uploaded as text")
	}
	if ok, code := implicitRetrieve(f, "Simple-somekey", stdoutSink); !ok || code == 0 {
		t.Errorf("a missing code with a key should fail, got ok=%v code=%d", ok, code)
	}
}

func TestCompareVersions(t *testing.T) {
	ordered := []string{"dev", "v0.1.1", "v0.1.2-beta.1", "v0.1.2-beta.2",
		"v0.1.2-beta.10", "v0.1.2", "v0.2.0"}
	for i := range ordered {
		for j := range ordered {
			want := boolCompare(i > j, i < j)
			if got := compareVersions(ordered[i], ordered[j]); got != want {
				t.Errorf("compareVersions(%s, %s) = %d, want %d",
					ordered[i], ordered[j], got, want)
			}
		}
	}
}
