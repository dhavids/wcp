package main

import (
	"strings"
	"testing"
)

func TestRoute(t *testing.T) {
	cases := []struct {
		typed, routed, hint string
	}{
		{"list codes temp", "check temp", ""},
		{"list", "check", ""},
		{"list perm", "check perm", ""},
		{"list of things to buy", "list of things to buy", ""},
		{"list inbox", "inbox", ""},
		{"inbox list", "inbox", ""},
		{"list requests", "request list", ""},
		{"list hosts", "hosts", ""},
		{"list users", "admin users", ""},
		{"rm code 3b", "rm 3b", ""},
		{"rm 3b p2", "rm 3b p2", ""},
		{"rm inbox 2", "inbox rm 2", ""},
		{"inbox rm 2", "inbox rm 2", ""},
		{"keep inbox 1 -p", "inbox keep 1 -p", ""},
		{"open inbox 3", "inbox 3", ""},
		{"add request --note hi", "request --note hi", ""},
		{"add user alice --login", "add alice --login", ""},
		{"add host abc", "join abc", ""},
		{"add draft some text", "-a some text", ""},
		{"draft add some text", "-a some text", ""},
		{"get draft", routeDraft, ""},
		{"send draft", "-s", ""},
		{"clear draft", "--clear", ""},
		{"send buffer notes.txt", routeWcpc + " notes.txt", ""},
		{"get buffer 2", routeWcpp + " 2", ""},
		{"get log 5 -f", "log 5 -f", ""},
		{"send log all", "log send all", ""},
		{"log send -1", "log send -1", ""},
		{"drop queue all", "queue drop all", ""},
		{"set debug 10m", "debug 10m", ""},
		{"clear debug", "debug off", ""},
		{"update", "--update", ""},
		{"update beta", "--update --beta", ""},
		{"uninstall", "--uninstall", ""},
		{"switch host 2", "switch 2", ""},
		{"get key", "get key", ""},
		{"set user alice", "set user alice", ""},
		{"check perm", "check perm", "wcp list codes perm"},
		{"hosts", "hosts", "wcp list hosts"},
		{"inbox", "inbox", "wcp list inbox"},
		{"inbox 2", "inbox 2", "wcp open inbox 2"},
		{"request --note x", "request --note x", "wcp add request --note x"},
		{"log 5", "log 5", "wcp get log 5"},
		{"debug 10m", "debug 10m", "wcp set debug 10m"},
		{"debug off", "debug off", "wcp clear debug"},
		{"add alice", "add alice", "wcp add user alice"},
		{"user set alice", "set user alice", ""},
		{"host set https://x.ts.net", "set host https://x.ts.net", ""},
		{"inbox open 2", "inbox 2", ""},
		{"report.pdf", "report.pdf", ""},
		{"1a", "1a", ""},
	}
	for _, c := range cases {
		routed, hint := route(strings.Fields(c.typed))
		if got := strings.Join(routed, " "); got != c.routed || hint != c.hint {
			t.Errorf("route(%q) = %q, %q; want %q, %q",
				c.typed, got, hint, c.routed, c.hint)
		}
	}
}

func TestNotTextReasonLength(t *testing.T) {
	for text, refused := range map[string]bool{
		"list of things to buy":   false,
		"keep milk":               true,
		"get milk":                true,
		"get milk from the store": false,
		"a short":                 true,
	} {
		if got := notTextReason(text) != ""; got != refused {
			t.Errorf("notTextReason(%q) refused = %v, want %v", text, got, refused)
		}
	}
}
