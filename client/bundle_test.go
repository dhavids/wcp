package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestZipThenUnzipBeside(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "alpha")
	if err := os.MkdirAll(filepath.Join(dir, "pics", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "pics", "sub", "b.txt"), "beta")

	data, err := zipPaths([]string{
		filepath.Join(dir, "a.txt"), filepath.Join(dir, "pics"),
	})
	if err != nil {
		t.Fatalf("zipPaths: %v", err)
	}
	zipPath := filepath.Join(dir, "2-files.zip")
	if err := os.WriteFile(zipPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := unzipBeside(zipPath)
	if err != nil {
		t.Fatalf("unzipBeside: %v", err)
	}
	for name, want := range map[string]string{
		"a.txt": "alpha", filepath.Join("pics", "sub", "b.txt"): "beta",
	} {
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	// A second unzip picks a fresh folder rather than mixing files
	again, err := unzipBeside(zipPath)
	if err != nil || again == out {
		t.Errorf("second unzip = %q, %v; want a new folder", again, err)
	}
}

func TestUnzipRefusesEscapingEntry(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bad.zip")
	file, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, _ := archive.Create("../escaped.txt")
	entry.Write([]byte("x"))
	archive.Close()
	file.Close()

	if _, err := unzipBeside(zipPath); err == nil {
		t.Error("an entry pointing outside the folder should be refused")
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); err == nil {
		t.Error("the escaping entry was written")
	}
}
