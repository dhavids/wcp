package main

import (
	"path/filepath"
	"testing"

	"wcp/utils/config"
)

func sandboxIdentity(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
}

func TestIsVerbCommand(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"set", "key", "abc"}, true},
		{[]string{"get", "crid"}, false},
		{[]string{"clear", "user"}, true},
		{[]string{"set", "hotkey", "copy"}, true},
		{[]string{"get", "history"}, true},
		{[]string{"get", "history", "10"}, true},
		{[]string{"set", "history"}, false},
		{[]string{"notes.txt"}, false},
		{[]string{"set"}, false},
		{[]string{}, false},
	}
	for _, c := range cases {
		if got := isVerbCommand(c.args); got != c.want {
			t.Errorf("isVerbCommand(%v) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestSetGetClearKeyVerbs(t *testing.T) {
	sandboxIdentity(t)

	if code := runVerb([]string{"set", "key"}); code != 0 {
		t.Fatalf("set key (generate) exit = %d", code)
	}
	key, err := config.ReadStoredKey()
	if err != nil || key == "" || key[0] != 'A' {
		t.Fatalf("generated key = %q, err %v; want non-empty starting with A", key, err)
	}

	if code := runVerb([]string{"clear", "key"}); code != 0 {
		t.Fatalf("clear key exit = %d", code)
	}
	if got, _ := config.ReadStoredKey(); got != "" {
		t.Errorf("after clear, stored key = %q, want empty", got)
	}
}

func mustGenKey(t *testing.T, n int) string {
	t.Helper()
	key, err := config.GenKey(n)
	if err != nil {
		t.Fatalf("GenKey: %v", err)
	}
	return key
}
