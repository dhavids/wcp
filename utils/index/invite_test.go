package index

import (
	"testing"
	"time"
)

func TestInviteWorksOnce(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	code, _, err := s.InviteSet("alice", []byte("bundle"), 0, now)
	if err != nil {
		t.Fatalf("InviteSet: %v", err)
	}
	got, ok, err := s.InviteTake("alice", code, now)
	if err != nil || !ok || string(got) != "bundle" {
		t.Fatalf("first take: got %q ok=%v err=%v", got, ok, err)
	}
	if _, ok, _ := s.InviteTake("alice", code, now); ok {
		t.Fatal("a join code should only work once")
	}
}

func TestInviteReplacedAndExpires(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	first, _, _ := s.InviteSet("alice", []byte("one"), 0, now)
	second, _, _ := s.InviteSet("alice", []byte("two"), 0, now)
	if _, ok, _ := s.InviteTake("alice", first, now); ok {
		t.Fatal("a newer invite should replace the older one")
	}
	if _, ok, _ := s.InviteTake("alice", second, now.Add(InviteLife+time.Second)); ok {
		t.Fatal("an invite should stop working after InviteLife")
	}
}

func TestInviteLifeAskedAndCapped(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	code, expires, _ := s.InviteSet("alice", []byte("one"), 2*time.Hour, now)
	if !expires.Equal(now.Add(2 * time.Hour)) {
		t.Fatalf("expires = %v, want 2 hours on", expires)
	}
	if _, ok, _ := s.InviteTake("alice", code, now.Add(90*time.Minute)); !ok {
		t.Fatal("a 2 hour invite should still work after 90 minutes")
	}
	_, expires, _ = s.InviteSet("alice", []byte("two"), 30*24*time.Hour, now)
	if !expires.Equal(now.Add(MaxInviteLife)) {
		t.Fatalf("expires = %v, want it cut to MaxInviteLife", expires)
	}
}
