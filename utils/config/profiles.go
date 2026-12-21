package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Profile is one saved server login: the host, user, token and key
// files a device keeps for that server.
type Profile struct {
	N     int
	Host  string
	User  string
	Token string
	Key   string
}

// Public functions

// ProfilesDir returns the folder holding one subfolder per saved
// login, honoring $XDG_CONFIG_HOME.
func ProfilesDir() string {
	return filepath.Join(xdgConfigHome(), "wcp", "profiles")
}

// ListProfiles returns the saved logins in number order and the active
// one's number, first saving the active login as profile 1 when none
// is saved yet.
func ListProfiles() (profiles []Profile, active int, err error) {
	if err := SaveActiveProfile(); err != nil {
		return nil, 0, err
	}
	return listSaved()
}

// SaveActiveProfile copies the active login into its profile, making
// it profile 1 if no profile is saved yet. A device with no login
// saves nothing.
func SaveActiveProfile() error {
	host := readLine(HostPath())
	if host == "" {
		return nil
	}
	n := activeProfile()
	if n == 0 {
		n = nextProfile()
		if err := setActiveProfile(n); err != nil {
			return err
		}
	}
	return copyLogin(loginPaths(), profilePaths(n))
}

// AddActiveProfile records the login just written to the active files
// as a profile and makes it active: the one already saved for the
// same host and user is replaced, else it gets the next number.
func AddActiveProfile() (int, error) {
	host, user := readLine(HostPath()), readLine(UserPath())
	profiles, _, err := listSaved()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range profiles {
		if p.Host == host && p.User == user {
			n = p.N
		}
	}
	if n == 0 {
		n = nextProfile()
	}
	if err := copyLogin(loginPaths(), profilePaths(n)); err != nil {
		return 0, err
	}
	return n, setActiveProfile(n)
}

// ActivateProfile saves the active login, then makes profile n active
// by copying its files over the active ones.
func ActivateProfile(n int) error {
	if _, err := os.Stat(profileDir(n)); err != nil {
		return fmt.Errorf("config: no server %d (wcp hosts lists them)", n)
	}
	if err := SaveActiveProfile(); err != nil {
		return err
	}
	if err := copyLogin(profilePaths(n), loginPaths()); err != nil {
		return err
	}
	return setActiveProfile(n)
}

// RemoveProfile deletes profile n. Removing the active one also clears
// the active login, and the caller picks the next one.
func RemoveProfile(n int) error {
	if _, err := os.Stat(profileDir(n)); err != nil {
		return fmt.Errorf("config: no server %d (wcp hosts lists them)", n)
	}
	if n == activeProfile() {
		for _, path := range loginPaths() {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("config: %w", err)
			}
		}
		os.Remove(activeMarkerPath())
	}
	if err := os.RemoveAll(profileDir(n)); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// ServerTagDue reports whether output should name the server: only on
// a device with more than one, on the first use after a switch and
// every 10th after that.
func ServerTagDue() bool {
	profiles, _, err := listSaved()
	if err != nil || len(profiles) < 2 {
		return false
	}
	path := filepath.Join(ProfilesDir(), "shown")
	count, _ := strconv.Atoi(readLine(path))
	os.WriteFile(path, []byte(strconv.Itoa(count+1)+"\n"), 0o600)
	return count%10 == 0
}

// Helpers

func profileDir(n int) string {
	return filepath.Join(ProfilesDir(), strconv.Itoa(n))
}

func activeMarkerPath() string {
	return filepath.Join(ProfilesDir(), "active")
}

func loginPaths() []string {
	return []string{HostPath(), UserPath(), TokenPath(), KeyPath(), RoutesPath()}
}

func profilePaths(n int) []string {
	dir := profileDir(n)
	return []string{
		filepath.Join(dir, "host"), filepath.Join(dir, "user"),
		filepath.Join(dir, "token"), filepath.Join(dir, "key"),
		filepath.Join(dir, "routes"),
	}
}

// listSaved lists profiles in number order without first saving the
// active login.
func listSaved() ([]Profile, int, error) {
	entries, err := os.ReadDir(ProfilesDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("config: %w", err)
	}

	var out []Profile
	for _, e := range entries {
		n, convErr := strconv.Atoi(e.Name())
		if !e.IsDir() || convErr != nil {
			continue
		}
		paths := profilePaths(n)
		out = append(out, Profile{
			N: n, Host: readLine(paths[0]), User: readLine(paths[1]),
			Token: secretOrEmpty(paths[2]), Key: secretOrEmpty(paths[3]),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out, activeProfile(), nil
}

func activeProfile() int {
	n, _ := strconv.Atoi(readLine(activeMarkerPath()))
	return n
}

// setActiveProfile marks n active and restarts the server-name count.
func setActiveProfile(n int) error {
	if err := os.MkdirAll(ProfilesDir(), 0o700); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	os.Remove(filepath.Join(ProfilesDir(), "shown"))
	data := []byte(strconv.Itoa(n) + "\n")
	if err := os.WriteFile(activeMarkerPath(), data, 0o600); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

func nextProfile() int {
	profiles, _, _ := listSaved()
	n := 1
	for _, p := range profiles {
		n = max(n, p.N+1)
	}
	return n
}

// copyLogin copies each file in from to the same place in to, removing
// a target whose source is missing.
func copyLogin(from, to []string) error {
	for i := range from {
		data, err := os.ReadFile(from[i])
		if errors.Is(err, os.ErrNotExist) {
			os.Remove(to[i])
			continue
		}
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(to[i]), 0o700); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if err := os.WriteFile(to[i], data, 0o600); err != nil {
			return fmt.Errorf("config: %w", err)
		}
	}
	return nil
}

// secretOrEmpty reads a token or key file, "" when it can't be opened.
func secretOrEmpty(path string) string {
	value, _ := readSecret(path)
	return value
}

// readLine returns a small file's content without surrounding space,
// or "" when it is missing.
func readLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
