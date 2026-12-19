package index

import (
	"os"
	"time"
)

const (
	inviteFile = "invite.json"

	// InviteLife is how long a join code works if nobody uses it.
	InviteLife = 20 * time.Minute
)

// inviteData is invite.json's shape: a user's one live join code and the
// encrypted bundle it hands out.
type inviteData struct {
	Code    string    `json:"code"`
	Bundle  []byte    `json:"bundle"`
	Expires time.Time `json:"expires"`
}

// Public functions

// InviteSet stores bundle as user's only live invite under a new random
// "j" code, replacing any earlier invite, and returns the code.
func (s *Store) InviteSet(user string, bundle []byte, now time.Time) (string, error) {
	suffix, err := randomWebSuffix()
	if err != nil {
		return "", err
	}
	data := inviteData{Code: "j" + suffix, Bundle: bundle, Expires: now.Add(InviteLife)}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.saveJSON(user, inviteFile, &data); err != nil {
		return "", err
	}
	return data.Code, nil
}

// InviteTake returns the bundle behind user's live invite and deletes
// it, so a join code works once. ok is false when code isn't the live
// invite or it has expired.
func (s *Store) InviteTake(user, code string, now time.Time) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var data inviteData
	if err := s.loadJSON(user, inviteFile, &data); err != nil {
		return nil, false, err
	}
	if data.Code == "" || data.Code != code || now.After(data.Expires) {
		return nil, false, nil
	}
	if err := os.Remove(s.userFile(user, inviteFile)); err != nil {
		return nil, false, err
	}
	return data.Bundle, true, nil
}
