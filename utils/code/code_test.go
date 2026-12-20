package code

import "testing"

func TestIsWcpHostCode(t *testing.T) {
	cases := map[string]bool{
		"p1": true, "p42": true, "t10": true, "sbhyf2": true, "sbhyf2k": true,
		"P1": true, "T3": true,
		"Tuesday": false, "sab12": false, "sbhyf2kq": false, "wbhyf": false,
		"p": false, "s-abcd": false,
	}
	for candidate, want := range cases {
		if got := IsWcpHostCode(candidate); got != want {
			t.Errorf("IsWcpHostCode(%q) = %v, want %v", candidate, got, want)
		}
	}
}
