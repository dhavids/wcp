package code

import "testing"

func TestIsWcpHostCode(t *testing.T) {
	cases := map[string]bool{
		"P1": true, "P42": true, "T10": true, "SBHYF2": true, "Sab12c": true,
		"Tuesday": false, "Sab12": false, "WBHYF": false, "P": false, "p1": false,
	}
	for candidate, want := range cases {
		if got := IsWcpHostCode(candidate); got != want {
			t.Errorf("IsWcpHostCode(%q) = %v, want %v", candidate, got, want)
		}
	}
}
