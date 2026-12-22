package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"wcp/utils/backend"
	"wcp/utils/config"
)

// inboxSeenPath holds, per server and user, the newest inbox item
// number this device has told the user about: "host user number" lines.
func inboxSeenPath() string {
	return filepath.Join(filepath.Dir(config.DebugLogPath()), "inbox-seen")
}

// tellNewInbox prints, once per new item, that the inbox holds items
// this device hasn't mentioned yet, from the summary the last reply
// carried. The hotkey daemon has no one to tell, so it leaves the
// notice for the next command.
func tellNewInbox() {
	note := backend.LastInbox()
	if note.Host == "" || isHotkeyDaemon {
		return
	}
	user, _ := config.ReadStoredUser()
	if note.Newest <= inboxSeen(note.Host, user) {
		return
	}
	markInboxSeen(note.Host, user, note.Newest)
	items := "1 item"
	if note.Count != 1 {
		items = fmt.Sprintf("%d items", note.Count)
	}
	fmt.Fprintf(os.Stderr, "wcp: something new in your inbox (%s): wcp list inbox\n", items)
}

// markInboxListed records that the user has just seen the inbox, so the
// notice doesn't repeat what they saw.
func markInboxListed() {
	if note := backend.LastInbox(); note.Host != "" {
		user, _ := config.ReadStoredUser()
		markInboxSeen(note.Host, user, note.Newest)
	}
}

// Helpers

func inboxSeen(host, user string) int {
	data, _ := os.ReadFile(inboxSeenPath())
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == host && fields[1] == user {
			n, _ := strconv.Atoi(fields[2])
			return n
		}
	}
	return 0
}

func markInboxSeen(host, user string, newest int) {
	path := inboxSeenPath()
	data, _ := os.ReadFile(path)
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && !(fields[0] == host && fields[1] == user) {
			lines = append(lines, line)
		}
	}
	lines = append(lines, fmt.Sprintf("%s %s %d", host, user, newest))
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}
