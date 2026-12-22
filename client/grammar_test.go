package main

import (
	"strings"
	"testing"
)

func TestRoute(t *testing.T) {
	// @ stands for the \x00 that starts route's internal words
	cases := []struct{ typed, routed string }{
		{"list codes temp", "@codes temp"},
		{"list", "@codes"},
		{"list perm", "@codes perm"},
		{"list of things to buy", "list of things to buy"},
		{"list inbox", "@inbox"},
		{"inbox list", "@inbox"},
		{"list requests", "@request list"},
		{"list hosts", "@hosts"},
		{"list users", "admin users"},
		{"rm code 3b", "rm 3b"},
		{"rm 3b p2", "rm 3b p2"},
		{"rm inbox 2", "@inbox rm 2"},
		{"inbox rm 2", "@inbox rm 2"},
		{"keep inbox 1 -p", "@inbox keep 1 -p"},
		{"open inbox 3", "@inbox 3"},
		{"open inbox 3 -o x", "@inbox 3 -o x"},
		{"open inbox", "@inbox open"},
		{"inbox open 2", "@inbox 2"},
		{"add request --note hi", "@request --note hi"},
		{"add user alice --login", "@add-user alice --login"},
		{"add host abc", "join abc"},
		{"add draft some text", "@draft-add some text"},
		{"draft add some text", "@draft-add some text"},
		{"get draft", "@draft"},
		{"send draft", "@draft-send"},
		{"clear draft", "@draft-clear"},
		{"send buffer notes.txt", "@wcpc notes.txt"},
		{"get buffer 2", "@wcpp 2"},
		{"get log 5 -f", "@log 5 -f"},
		{"send log all", "@log send all"},
		{"log send -1", "@log send -1"},
		{"drop queue all", "@queue drop all"},
		{"set debug 10m", "@debug 10m"},
		{"clear debug", "@debug off"},
		{"update", "@update"},
		{"update beta", "@update beta"},
		{"uninstall", "@uninstall"},
		{"switch host 2", "switch 2"},
		{"get server", "@server get"},
		{"get key", "get key"},
		{"set user alice", "set user alice"},
		{"user set alice", "set user alice"},
		{"host set https://x.ts.net", "set host https://x.ts.net"},
		// the old forms stay as typed, and no handler takes them
		{"check perm", "check perm"},
		{"hosts", "hosts"},
		{"inbox", "inbox"},
		{"inbox 2", "inbox 2"},
		{"request --note x", "request --note x"},
		{"debug off", "debug off"},
		{"add alice", "add alice"},
		{"serve --install", "serve --install"},
		{"report.pdf", "report.pdf"},
		{"1a", "1a"},
	}
	for _, c := range cases {
		routed := route(strings.Fields(c.typed))
		got := strings.ReplaceAll(strings.Join(routed, " "), "\x00", "@")
		if got != c.routed {
			t.Errorf("route(%q) = %q; want %q", c.typed, got, c.routed)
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
