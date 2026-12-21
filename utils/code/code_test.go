package code

import "testing"

func TestIsWcpHostCode(t *testing.T) {
	cases := map[string]bool{
		"p1": true, "p42": true, "t10": true, "sbhyf2": true, "sbhyf2k": true,
		"P1": true, "T3": true, "1a": true, "20c": true, "31aa": true, "4B": true,
		"32a": true, "123a": true,
		"Tuesday": false, "sab12": false, "sbhyf2kq": false, "wbhyf": false,
		"p": false, "s-abcd": false, "20": false, "a": false,
		"0a": false, "05a": false, "2a1": false, "2abcde": false,
	}
	for candidate, want := range cases {
		if got := IsWcpHostCode(candidate); got != want {
			t.Errorf("IsWcpHostCode(%q) = %v, want %v", candidate, got, want)
		}
	}
}

func TestDayCodeRoundTrip(t *testing.T) {
	for _, n := range []int{1, 2, 26, 27, 52, 53, 702, 703} {
		code := FormatDayCode(20, n)
		day, got, ok := ParseDayCode(code)
		if !ok || day != 20 || got != n {
			t.Errorf("%s parsed as %d %d %v, want 20 %d", code, day, got, ok, n)
		}
	}
	if got := FormatDayCode(4, 2); got != "4b" {
		t.Errorf("FormatDayCode(4, 2) = %s, want 4b", got)
	}
}
