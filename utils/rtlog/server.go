package rtlog

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// serverMaxBytes is the size at which a server log rotates.
	serverMaxBytes = 5 << 20
	// serverGenerations is how many rotated files a server log keeps
	// besides the live one (server.log.1, server.log.2).
	serverGenerations = 2
	// TallyWindow is how long routine events are counted before one
	// summary line is written for them.
	TallyWindow = 5 * time.Minute
)

// servers holds one ServerLog per path, so every part of a server
// process shares its tallies and lock.
var servers sync.Map

// ServerLog is a server's request log: one JSON line per event in a
// size-rotated file. Routine events are tallied into one summary line
// per TallyWindow instead of a line each; failures are written at once.
// A nil *ServerLog logs nothing.
type ServerLog struct {
	path    string
	mu      sync.Mutex
	tallies map[string]*tally
}

// tally counts one routine event, for one user, since start.
type tally struct {
	event       string
	user        string
	start       time.Time
	ok          int
	failed      int
	bytes       int64
	lastFailure map[string]any
}

// Public functions

// OpenServer returns the log writing to path, the same one for every
// caller in this process.
func OpenServer(path string) *ServerLog {
	l, _ := servers.LoadOrStore(path, &ServerLog{path: path, tallies: map[string]*tally{}})
	return l.(*ServerLog)
}

// FlushServers writes the pending tallies of every open server log, for
// a server about to stop.
func FlushServers() {
	servers.Range(func(_, l any) bool {
		l.(*ServerLog).Flush()
		return true
	})
}

// Event writes ev with fields now.
func (l *ServerLog) Event(ev string, fields map[string]any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.write(ev, fields, time.Now())
}

// Tally counts a routine ev for user. A failure is also written at once
// as ev+".failed" with fields; a "bytes" field is summed.
func (l *ServerLog) Tally(ev, user string, ok bool, fields map[string]any) {
	if l == nil {
		return
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	key := ev + " " + user
	t := l.tallies[key]
	if t != nil && now.Sub(t.start) >= TallyWindow {
		l.writeTally(t, now)
		t = nil
	}
	if t == nil {
		t = &tally{event: ev, user: user, start: now}
		l.tallies[key] = t
	}
	if !ok {
		t.failed++
		t.lastFailure = fields
		l.write(ev+".failed", fields, now)
		return
	}
	t.ok++
	if n, isInt := fields["bytes"].(int64); isInt {
		t.bytes += n
	}
}

// FlushExpired writes the summary of every tally whose window passed.
func (l *ServerLog) FlushExpired() {
	l.flush(func(t *tally, now time.Time) bool {
		return now.Sub(t.start) >= TallyWindow
	})
}

// Flush writes the summary of every pending tally.
func (l *ServerLog) Flush() {
	l.flush(func(*tally, time.Time) bool { return true })
}

// Tail writes the last n lines of the log at path to w, readably, then
// with follow keeps writing new lines as they arrive.
func Tail(w io.Writer, path string, n int, follow bool) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) && follow {
		f, err = waitForFile(path)
	}
	if err != nil {
		return err
	}
	defer f.Close()

	var lines []string
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		lines = append(lines, line)
		if len(lines) > n {
			lines = lines[1:]
		}
	}
	for _, line := range lines {
		fmt.Fprintln(w, FormatServerLine(line))
	}
	for follow {
		line, err := reader.ReadString('\n')
		if err == io.EOF {
			time.Sleep(time.Second)
			continue
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(w, FormatServerLine(line))
	}
	return nil
}

// FormatServerLine turns one JSON line into "time  event  key=value...",
// or returns it as it is when it isn't JSON.
func FormatServerLine(line string) string {
	line = strings.TrimSpace(line)
	var obj map[string]any
	if json.Unmarshal([]byte(line), &obj) != nil {
		return line
	}
	ts, _ := obj["ts"].(string)
	ev, _ := obj["ev"].(string)
	delete(obj, "ts")
	delete(obj, "ev")
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []string{strings.Replace(ts, "T", " ", 1), ev}
	for _, k := range keys {
		value, err := json.Marshal(obj[k])
		if err != nil {
			continue
		}
		out = append(out, k+"="+strings.Trim(string(value), `"`))
	}
	return strings.Join(out, "  ")
}

// Helpers

// flush writes and clears the tallies due reports as due.
func (l *ServerLog) flush(due func(*tally, time.Time) bool) {
	if l == nil {
		return
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, t := range l.tallies {
		if due(t, now) {
			l.writeTally(t, now)
			delete(l.tallies, key)
		}
	}
}

// writeTally writes t's summary; l.mu is held. A tally of failures only
// writes nothing more, since each failure was written already.
func (l *ServerLog) writeTally(t *tally, now time.Time) {
	if t.ok == 0 {
		return
	}
	fields := map[string]any{
		"user": t.user, "ok": t.ok, "span_s": int(now.Sub(t.start).Seconds()),
	}
	if t.bytes > 0 {
		fields["bytes"] = t.bytes
	}
	if t.failed > 0 {
		fields["failed"] = t.failed
		fields["last_failure"] = t.lastFailure
	}
	l.write(t.event, fields, now)
}

// write appends one line, rotating the file first once it's too big;
// l.mu is held. Failures are dropped: logging must never break serving.
func (l *ServerLog) write(ev string, fields map[string]any, now time.Time) {
	obj := map[string]any{"ts": now.Format("2006-01-02T15:04:05"), "ev": ev}
	for k, v := range fields {
		obj[k] = v
	}
	line, err := json.Marshal(obj)
	if err != nil {
		return
	}
	l.rotate()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// rotate shifts server.log to .1, .1 to .2 and so on once it passes
// serverMaxBytes; l.mu is held.
func (l *ServerLog) rotate() {
	info, err := os.Stat(l.path)
	if err != nil || info.Size() < serverMaxBytes {
		return
	}
	for i := serverGenerations - 1; i > 0; i-- {
		os.Rename(fmt.Sprintf("%s.%d", l.path, i), fmt.Sprintf("%s.%d", l.path, i+1))
	}
	os.Rename(l.path, l.path+".1")
}

// waitForFile opens path once it exists, checking every second.
func waitForFile(path string) (*os.File, error) {
	for {
		f, err := os.Open(path)
		if !os.IsNotExist(err) {
			return f, err
		}
		time.Sleep(time.Second)
	}
}
