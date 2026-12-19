package host

import "testing"

func TestParseSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"1gb", 1 << 30},
		{"2GB", 2 << 30},
		{"500mb", 500 << 20},
		{"10kb", 10 << 10},
		{"1073741824", 1 << 30},
		{"0.5gb", (1 << 30) / 2},
	}
	for _, c := range cases {
		got, err := parseSize(c.in)
		if err != nil {
			t.Fatalf("parseSize(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("parseSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseSizeRejectsGarbage(t *testing.T) {
	if _, err := parseSize("not-a-size"); err == nil {
		t.Fatal("expected an error for a non-numeric size")
	}
}
