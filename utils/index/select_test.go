package index

import (
	"fmt"
	"testing"
)

// codesOf extracts just the Code field, for readable test failures.
func codesOf(entries []CodeEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Code
	}
	return out
}

func makeEntries(n int) []CodeEntry {
	out := make([]CodeEntry, n)
	for i := range out {
		out[i] = CodeEntry{Code: fmt.Sprintf("T0%d", i+1)}
	}
	return out
}

func TestSelectDefaultListsAllAtOrBelowThreshold(t *testing.T) {
	entries := makeEntries(10)
	got := SelectDefault(entries)
	if len(got) != 10 {
		t.Fatalf("expected all 10 entries, got %d", len(got))
	}
}

func TestSelectDefaultCondensesAboveThreshold(t *testing.T) {
	entries := makeEntries(20)
	got := SelectDefault(entries)
	if len(got) != 9 {
		t.Fatalf("expected 3+3+3 = 9 entries, got %d: %v", len(got), codesOf(got))
	}

	first, middle, last := got[:3], got[3:6], got[6:9]
	if first[0].Code != entries[0].Code {
		t.Fatalf(
			"expected first group to start at the oldest entry, got %v", codesOf(first),
		)
	}
	if last[2].Code != entries[len(entries)-1].Code {
		t.Fatalf(
			"expected the last group to end at the newest entry, got %v", codesOf(last),
		)
	}

	seen := map[string]bool{}
	for _, e := range append(append(first, middle...), last...) {
		if seen[e.Code] {
			t.Fatalf("entry %s appeared in more than one group", e.Code)
		}
		seen[e.Code] = true
	}
}

func TestSelectDefaultNoOverlapJustAboveThreshold(t *testing.T) {
	entries := makeEntries(11)
	got := SelectDefault(entries)

	seen := map[string]int{}
	for _, e := range got {
		seen[e.Code]++
	}
	for code, count := range seen {
		if count > 1 {
			t.Fatalf("entry %s selected %d times", code, count)
		}
	}
}

func TestSelectRange(t *testing.T) {
	entries := makeEntries(10)

	got, err := SelectRange(entries, 2, 5)
	if err != nil {
		t.Fatalf("SelectRange: %v", err)
	}
	want := []string{"T02", "T03", "T04", "T05"}
	if !equalCodes(got, want) {
		t.Fatalf("got %v, want %v", codesOf(got), want)
	}
}

func TestSelectRangeClampsPastEnd(t *testing.T) {
	entries := makeEntries(3)

	got, err := SelectRange(entries, 2, 100)
	if err != nil {
		t.Fatalf("SelectRange: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected the range to clamp to the last entry, got %d", len(got))
	}
}

func TestSelectRangeRejectsInvalidBounds(t *testing.T) {
	entries := makeEntries(5)

	if _, err := SelectRange(entries, 0, 2); err == nil {
		t.Fatal("expected an error for a from < 1")
	}
	if _, err := SelectRange(entries, 4, 2); err == nil {
		t.Fatal("expected an error for to < from")
	}
}

func equalCodes(got []CodeEntry, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i, e := range got {
		if e.Code != want[i] {
			return false
		}
	}
	return true
}
