package index

import (
	"testing"
	"time"
)

func TestInviteWorksOnce(t *testing.T) {
	s := newTestStore(t)
	now := mustParseDay(t, "2026-01-05")

	code, err := s.InviteSet("alice", []byte("bundle"), now)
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

	first, _ := s.InviteSet("alice", []byte("one"), now)
	second, _ := s.InviteSet("alice", []byte("two"), now)
	if _, ok, _ := s.InviteTake("alice", first, now); ok {
		t.Fatal("a newer invite should replace the older one")
	}
	if _, ok, _ := s.InviteTake("alice", second, now.Add(InviteLife+time.Second)); ok {
		t.Fatal("an invite should stop working after InviteLife")
	}
}
