package main

import "testing"

func TestParseJoinLine(t *testing.T) {
	cases := []struct {
		line, host, user, code, key string
	}{
		{"100.101.102.103:8081/alice/jk3p9q-Xh3k", "http://100.101.102.103:8081",
			"alice", "jk3p9q", "Xh3k"},
		{"https://cp.example/x/bob/jabcde-K1", "https://cp.example/x", "bob", "jabcde", "K1"},
	}
	for _, c := range cases {
		host, user, code, key, err := parseJoinLine(c.line)
		if err != nil || host != c.host || user != c.user || code != c.code || key != c.key {
			t.Errorf("parseJoinLine(%q) = %q %q %q %q %v", c.line, host, user, code, key, err)
		}
	}
	for _, bad := range []string{"alice/jk3p9q-Xh3k", "h/alice/jk3p9q", "h//j-k"} {
		if _, _, _, _, err := parseJoinLine(bad); err == nil {
			t.Errorf("parseJoinLine(%q) should fail", bad)
		}
	}
}
