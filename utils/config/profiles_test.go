package config

import "testing"

func TestProfilesSwitchAndRemove(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	login := func(host, user, token string) {
		t.Helper()
		if WriteStoredHost(host) != nil || WriteStoredUser(user) != nil ||
			WriteStoredToken(token) != nil {
			t.Fatal("writing login")
		}
	}

	login("http://one:8081", "alice", "tok1")
	if err := SaveActiveProfile(); err != nil {
		t.Fatal(err)
	}
	login("https://two.example", "alice", "tok2")
	if n, err := AddActiveProfile(); n != 2 || err != nil {
		t.Fatalf("AddActiveProfile = %d, %v", n, err)
	}
	// Joining the same host and user again replaces, not adds
	login("https://two.example", "alice", "tok3")
	if n, _ := AddActiveProfile(); n != 2 {
		t.Fatalf("rejoin made profile %d, want 2", n)
	}

	if err := ActivateProfile(1); err != nil {
		t.Fatal(err)
	}
	if token, _ := ReadStoredToken(); token != "tok1" {
		t.Fatalf("after switching to 1 the token is %q", token)
	}
	profiles, active, err := ListProfiles()
	if err != nil || len(profiles) != 2 || active != 1 || profiles[1].Token != "tok3" {
		t.Fatalf("ListProfiles = %+v, %d, %v", profiles, active, err)
	}

	if err := RemoveProfile(1); err != nil {
		t.Fatal(err)
	}
	if host, _ := ReadStoredHost(); host != "" {
		t.Fatalf("removing the active profile left host %q", host)
	}
}
