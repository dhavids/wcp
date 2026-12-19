package index

import "testing"

func TestBrowserUnlock(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	id, secret, err := s.BrowserAdd("alice", "4821", now)
	if err != nil {
		t.Fatalf("BrowserAdd: %v", err)
	}
	got, _, known, err := s.BrowserUnlock("alice", id, "4821", now)
	if err != nil || !known || got != secret {
		t.Fatalf("right PIN: got %q known=%v err=%v", got, known, err)
	}
	got, left, known, _ := s.BrowserUnlock("alice", id, "0000", now)
	if got != "" || !known || left != MaxPinTries-1 {
		t.Fatalf("wrong PIN: got %q left=%d known=%v", got, left, known)
	}
	if _, _, known, _ := s.BrowserUnlock("bob", id, "4821", now); known {
		t.Fatal("a browser should only unlock for its own user")
	}
}

func TestBrowserSignedOutAfterWrongPins(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	id, _, _ := s.BrowserAdd("alice", "4821", now)
	for i := 0; i < MaxPinTries; i++ {
		s.BrowserUnlock("alice", id, "0000", now)
	}
	if _, _, known, _ := s.BrowserUnlock("alice", id, "4821", now); known {
		t.Fatal("too many wrong PINs should sign the browser out")
	}
}
