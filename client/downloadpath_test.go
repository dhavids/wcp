package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutFilePath(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	for _, c := range []struct {
		out, want string
		ok        bool
	}{
		{filepath.Join(dir, "a.txt"), filepath.Join(dir, "a.txt"), true},
		{"b.txt", filepath.Join(dir, "b.txt"), true},
		{"sub/c.txt", filepath.Join(dir, "sub", "c.txt"), true},
		{"sub", filepath.Join(dir, "sub", "orig.png"), true},
		{"missing/d.txt", "", false},
		{"missing/", "", false},
	} {
		got, ok := outFilePath(c.out, "orig.png")
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("outFilePath(%q) = %q, %v; want %q, %v", c.out, got, ok, c.want, c.ok)
		}
	}
}
