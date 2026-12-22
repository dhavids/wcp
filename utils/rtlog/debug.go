package rtlog

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"wcp/utils/config"
)

const (
	// DebugMax is the longest debug logging may stay on.
	DebugMax = 24 * time.Hour
	// debugMaxBytes is the size at which the debug log rotates to ".1".
	debugMaxBytes = 5 << 20
	// debugRecheck is how often a long-running process, such as the
	// hotkey daemon, rereads whether debug logging is on.
	debugRecheck = 5 * time.Second
)

// debug caches the debug switch and serializes writes to its log.
var debug struct {
	mu      sync.Mutex
	checked time.Time
	until   time.Time
}

// Public functions

// DebugUntil returns when debug logging stops, or the zero time when it
// is off.
func DebugUntil() time.Time {
	debug.mu.Lock()
	defer debug.mu.Unlock()
	return debugUntilLocked()
}

// DebugOn reports whether debug logging is on.
func DebugOn() bool {
	return !DebugUntil().IsZero()
}

// SetDebug turns debug logging on until until, or off for the zero time.
func SetDebug(until time.Time) error {
	debug.mu.Lock()
	debug.checked = time.Time{}
	debug.mu.Unlock()
	path := config.DebugUntilPath()
	if until.IsZero() {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.FormatInt(until.Unix(), 10)+"\n"), 0o600)
}

// Debug writes one line to the debug log for step, with fields given as
// key, value pairs, when debug logging is on. Callers never pass tokens,
// keys, file contents or clipboard text, only sizes, names and times.
func Debug(step string, fields ...any) {
	debug.mu.Lock()
	defer debug.mu.Unlock()
	if debugUntilLocked().IsZero() {
		return
	}
	obj := map[string]any{"ts": now(), "ev": step, "pid": os.Getpid()}
	for i := 0; i+1 < len(fields); i += 2 {
		if key, ok := fields[i].(string); ok {
			obj[key] = fields[i+1]
		}
	}
	line, err := json.Marshal(obj)
	if err != nil {
		return
	}
	path := config.DebugLogPath()
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= debugMaxBytes {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// Ms returns the milliseconds since start, to a tenth, for a Debug field.
func Ms(start time.Time) float64 {
	return math.Round(float64(time.Since(start).Microseconds())/100) / 10
}

// Helpers

// debugUntilLocked rereads the switch when the cached value is stale;
// debug.mu must be held.
func debugUntilLocked() time.Time {
	if time.Since(debug.checked) > debugRecheck {
		debug.until = time.Time{}
		if data, err := os.ReadFile(config.DebugUntilPath()); err == nil {
			unix, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
			if err == nil {
				debug.until = time.Unix(unix, 0)
			}
		}
		debug.checked = time.Now()
	}
	if time.Now().After(debug.until) {
		return time.Time{}
	}
	return debug.until
}
