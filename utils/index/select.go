package index

import "fmt"

// condensedThreshold is the entry count past which SelectDefault
// switches from "list everything" to the first/median/last condensed
// view.
const condensedThreshold = 10

// condensedSpan is how many entries SelectDefault takes from each of
// the first, middle, and last groups.
const condensedSpan = 3

// Public functions

// SelectDefault backs `wcp check`'s plain form: every entry when
// there are at most condensedThreshold of them, else a condensed
// first/middle/last view sized by condensedSpan — the oldest few, a
// few around the median position, and the newest few. entries must
// already be ordered oldest-first.
func SelectDefault(entries []CodeEntry) []CodeEntry {
	if len(entries) <= condensedThreshold {
		return entries
	}

	first := entries[:condensedSpan]
	last := entries[len(entries)-condensedSpan:]

	mid := len(entries) / 2
	midStart := mid - condensedSpan/2
	if midStart < condensedSpan {
		midStart = condensedSpan
	}
	if midStart+condensedSpan > len(entries)-condensedSpan {
		midStart = len(entries) - condensedSpan - condensedSpan
	}
	middle := entries[midStart : midStart+condensedSpan]

	out := make([]CodeEntry, 0, condensedSpan*3)
	out = append(out, first...)
	out = append(out, middle...)
	out = append(out, last...)
	return out
}

// SelectRange backs `wcp check range <from>-<to>`: a 1-based,
// inclusive slice of entries, which must already be ordered
// oldest-first.
func SelectRange(entries []CodeEntry, from, to int) ([]CodeEntry, error) {
	if from < 1 || to < from {
		return nil, fmt.Errorf("index: invalid range %d-%d", from, to)
	}
	if from > len(entries) {
		return nil, nil
	}
	if to > len(entries) {
		to = len(entries)
	}
	return entries[from-1 : to], nil
}
