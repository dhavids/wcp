package index

import (
	"strings"
	"testing"
	"time"
)

func TestWebAddFormatsCode(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	code, err := s.WebAdd("alice", Entry{Filename: "a.txt", UploadedAt: now}, now)
	if err != nil {
		t.Fatalf("WebAdd: %v", err)
	}
	if len(code) != 1+webCodeLen || code[0] != 's' {
		t.Fatalf("expected an s + %d char code, got %q", webCodeLen, code)
	}
	for _, r := range code[1:] {
		if !strings.ContainsRune(webCodeAlphabet, r) {
			t.Fatalf("code %q has a character outside the base64 alphabet", code)
		}
	}
}

func TestWebAddAvoidsCollidingWithLiveEntries(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		entry := Entry{Filename: "a.txt", UploadedAt: now}
		code, err := s.WebAdd("alice", entry, now)
		if err != nil {
			t.Fatalf("WebAdd: %v", err)
		}
		if seen[code] {
			t.Fatalf("code %s collided with a still-live entry", code)
		}
		seen[code] = true
	}
}

func TestWebGetWithinWindow(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	code, err := s.WebAdd("alice", Entry{Filename: "a.txt", UploadedAt: now}, now)
	if err != nil {
		t.Fatalf("WebAdd: %v", err)
	}

	got, ok, err := s.WebGet("alice", code, now.Add(23*time.Hour))
	if err != nil {
		t.Fatalf("WebGet: %v", err)
	}
	if !ok || got.Filename != "a.txt" {
		t.Fatalf("expected a.txt still within the 24h window, got %+v ok=%v", got, ok)
	}
}

func TestWebGetEvictsPast24h(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	code, err := s.WebAdd("alice", Entry{Filename: "a.txt", UploadedAt: now}, now)
	if err != nil {
		t.Fatalf("WebAdd: %v", err)
	}

	_, ok, err := s.WebGet("alice", code, now.Add(25*time.Hour))
	if err != nil {
		t.Fatalf("WebGet: %v", err)
	}
	if ok {
		t.Fatal("expected the entry to have evicted past its fixed 24h window")
	}
}

func TestWebGetMissingCode(t *testing.T) {
	s := newTestStore(t)
	now := time.Now()

	_, ok, err := s.WebGet("alice", "W00042", now)
	if err != nil {
		t.Fatalf("WebGet: %v", err)
	}
	if ok {
		t.Fatal("expected no entry for a code that was never issued")
	}
}
