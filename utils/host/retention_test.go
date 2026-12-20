package host

import (
	"testing"
	"time"
)

func TestParseRetention(t *testing.T) {
	cases := map[string]time.Duration{
		"1": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "36h": 48 * time.Hour,
		"24h": 24 * time.Hour,
	}
	for text, want := range cases {
		if got, err := parseRetention(text); err != nil || got != want {
			t.Errorf("parseRetention(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	for _, text := range []string{"0", "-2", "366", "soon", "30m0"} {
		if _, err := parseRetention(text); err == nil {
			t.Errorf("parseRetention(%q) should fail", text)
		}
	}
}
