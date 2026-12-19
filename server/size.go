package main

import (
	"fmt"
	"strconv"
	"strings"
)

// sizeSuffixes must stay ordered longest-first — "gb"/"mb"/"kb" all
// end in "b", so checking the bare "b" suffix first would truncate
// the wrong character off a value like "1gb".
var sizeSuffixes = []struct {
	suffix string
	factor int64
}{
	{"gb", 1 << 30},
	{"mb", 1 << 20},
	{"kb", 1 << 10},
	{"b", 1},
}

// parseSize parses a human-friendly size like "1gb", "500mb", or a
// bare byte count, backing `server --set-quota`'s size argument.
func parseSize(s string) (int64, error) {
	trimmed := strings.TrimSpace(strings.ToLower(s))
	for _, suf := range sizeSuffixes {
		if !strings.HasSuffix(trimmed, suf.suffix) {
			continue
		}
		numStr := strings.TrimSuffix(trimmed, suf.suffix)
		n, err := strconv.ParseFloat(numStr, 64)
		if err != nil {
			return 0, fmt.Errorf("server: invalid size %q", s)
		}
		return int64(n * float64(suf.factor)), nil
	}

	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("server: invalid size %q (e.g. 1gb, 500mb, 1073741824)", s)
	}
	return n, nil
}
