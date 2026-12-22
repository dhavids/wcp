package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"wcp/utils/backend"
	"wcp/utils/config"
)

const (
	// queueRetryGap is the least time between two background sends.
	queueRetryGap = time.Minute

	// queueLockAge is when a sender's lock counts as left behind.
	queueLockAge = 15 * time.Minute
)

// queuedUpload is one upload waiting for its server: everything the
// upload request needs except the body, which sits beside it already
// encrypted.
type queuedUpload struct {
	ID       string    `json:"id"`
	Host     string    `json:"host"`
	User     string    `json:"user"`
	Mode     string    `json:"mode"`
	Filename string    `json:"filename"`
	Label    string    `json:"label"`
	Name     string    `json:"name"`
	EmitKey  string    `json:"emit_key"`
	Link     bool      `json:"link"`
	Queued   time.Time `json:"queued"`
}

// runQueue handles `wcp queue [send|drop <n|all>]`: lists uploads that
// are waiting for their server, sends them now, or discards them.
func runQueue(args []string) int {
	switch {
	case len(args) == 0:
		return listQueue()
	case args[0] == "send" && len(args) <= 2:
		quiet := len(args) == 2 && args[1] == "--quiet"
		return sendQueue(quiet)
	case args[0] == "drop" && len(args) == 2:
		return dropQueue(args[1])
	}
	printError("usage: wcp list queue | wcp send queue | wcp drop queue <n|all>")
	return 2
}

// enqueueUpload saves an upload that could not reach its server, to
// go out later by itself.
func enqueueUpload(q queuedUpload, body []byte) error {
	dir := config.QueueDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	q.ID = time.Now().UTC().Format("20060102T150405.000000000")
	q.Queued = time.Now()
	meta, err := json.Marshal(q)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, q.ID+".body"), body, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, q.ID+".json"), meta, 0o600)
}

// kickQueue reports uploads a background send finished, and starts a
// new background send when uploads wait and the last try is a minute old.
func kickQueue() {
	dir := config.QueueDir()
	if data, err := os.ReadFile(filepath.Join(dir, "sent")); err == nil {
		os.Remove(filepath.Join(dir, "sent"))
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if line != "" {
				printInfo(line)
			}
		}
	}

	waiting, _ := loadQueue()
	if len(waiting) == 0 {
		return
	}
	tried := filepath.Join(dir, "tried")
	info, err := os.Stat(tried)
	if err == nil && time.Since(info.ModTime()) < queueRetryGap {
		return
	}
	os.WriteFile(tried, nil, 0o600)

	exe, err := os.Executable()
	if err != nil {
		return
	}
	exe, _ = daemonExe(exe)
	cmd := exec.Command(exe, "queue", "send", "--quiet")
	detach(cmd)
	if cmd.Start() == nil {
		cmd.Process.Release()
	}
}

// Helpers

func listQueue() int {
	waiting, err := loadQueue()
	if err != nil {
		printError(err.Error())
		return 1
	}
	if len(waiting) == 0 {
		printInfo("No uploads are waiting.")
		return 0
	}
	for i, q := range waiting {
		fmt.Printf("%d  %-28s %-10s %s @ %s, queued %s\n", i+1, fitName(q.Name), q.Mode,
			q.User, q.Host, q.Queued.Local().Format("2006-01-02 15:04"))
	}
	return 0
}

// sendQueue sends every waiting upload whose server answers, in the
// order they were queued; quiet leaves its report for the next command.
func sendQueue(quiet bool) int {
	dir := config.QueueDir()
	lock := filepath.Join(dir, "sending")
	if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) < queueLockAge {
		if !quiet {
			printInfo("a send is already running")
		}
		return 0
	}
	os.MkdirAll(dir, 0o700)
	os.WriteFile(lock, nil, 0o600)
	defer os.Remove(lock)

	waiting, err := loadQueue()
	if err != nil {
		printError(err.Error())
		return 1
	}
	down := map[string]bool{}
	failed := 0
	for _, q := range waiting {
		if down[q.Host] {
			continue
		}
		code, err := sendQueued(q)
		var line string
		switch {
		case errors.Is(err, backend.ErrUnreachable) || errors.Is(err, backend.ErrNoServer):
			down[q.Host] = true
			failed++
			if !quiet {
				printWarn(fmt.Sprintf("%s still can't be reached", q.Host))
			}
			continue
		case err != nil:
			line = fmt.Sprintf("Queued %s could not be sent and was dropped: %v", q.Name, err)
			failed++
		default:
			line = fmt.Sprintf("Queued %s was sent: %s", q.Name, code)
		}
		os.Remove(filepath.Join(dir, q.ID+".json"))
		os.Remove(filepath.Join(dir, q.ID+".body"))
		if quiet {
			appendLine(filepath.Join(dir, "sent"), line)
		} else {
			printInfo(line)
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// sendQueued uploads q with the token of the saved login it belongs
// to, returning the printed code (with its key and link when it had one).
func sendQueued(q queuedUpload) (string, error) {
	body, err := os.ReadFile(filepath.Join(config.QueueDir(), q.ID+".body"))
	if err != nil {
		return "", err
	}
	token := ""
	profiles, _, _ := config.ListProfiles()
	for _, p := range profiles {
		if p.Host == q.Host && p.User == q.User {
			token = p.Token
		}
	}
	if token == "" {
		return "", fmt.Errorf("this device is no longer signed in to %s as %s",
			q.Host, q.User)
	}

	ctx, cancel := context.WithTimeout(context.Background(), backend.UploadMaxTime)
	defer cancel()
	assigned, err := backend.UploadWcpHost(ctx, q.Host, q.User, token, q.Mode,
		q.Filename, q.Label, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	out := q.User + "/" + assigned
	switch {
	case q.Link && q.EmitKey != "":
		out = shareLink(q.Host, q.User, assigned, q.EmitKey)
	case q.EmitKey != "":
		out += "-" + q.EmitKey
	}
	return out, nil
}

func dropQueue(which string) int {
	waiting, err := loadQueue()
	if err != nil {
		printError(err.Error())
		return 1
	}
	dropped := 0
	for i, q := range waiting {
		if which == "all" || which == fmt.Sprint(i+1) {
			os.Remove(filepath.Join(config.QueueDir(), q.ID+".json"))
			os.Remove(filepath.Join(config.QueueDir(), q.ID+".body"))
			printInfo("dropped " + q.Name)
			dropped++
		}
	}
	if dropped == 0 && which == "all" {
		printInfo("Nothing is queued.")
		return 0
	}
	if dropped == 0 {
		printError("No queued upload " + which + ".")
		return 1
	}
	return 0
}

// retargetQueue moves uploads waiting for oldHost to newHost, for when
// a server's address changes.
func retargetQueue(oldHost, newHost string) {
	waiting, _ := loadQueue()
	for _, q := range waiting {
		if q.Host != oldHost {
			continue
		}
		q.Host = newHost
		if meta, err := json.Marshal(q); err == nil {
			path := filepath.Join(config.QueueDir(), q.ID+".json")
			os.WriteFile(path, meta, 0o600)
		}
	}
}

// loadQueue returns the waiting uploads, oldest first.
func loadQueue() ([]queuedUpload, error) {
	paths, err := filepath.Glob(filepath.Join(config.QueueDir(), "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []queuedUpload
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var q queuedUpload
		if json.Unmarshal(data, &q) == nil {
			out = append(out, q)
		}
	}
	return out, nil
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}
