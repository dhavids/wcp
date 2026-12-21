package host

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// debugMax is the longest request debugging may stay on.
	debugMax = 24 * time.Hour
	// debugRecheck is how often a running server rereads debug.json.
	debugRecheck = 5 * time.Second
	// agentMax caps the User-Agent kept in a debug line.
	agentMax = 60
)

// debugSwitch is debug.json: request debugging is on until Until.
type debugSwitch struct {
	Until time.Time `json:"until"`
}

// debugState caches debug.json for a running server.
type debugState struct {
	mu      sync.Mutex
	checked time.Time
	until   time.Time
}

// setDebugFlagSet builds `--set-debug`'s flags, shared with helpText.
func setDebugFlagSet() (fs *flag.FlagSet, dataDir, life *string) {
	fs = flag.NewFlagSet("server --set-debug", flag.ContinueOnError)
	dataDir = fs.String("data-dir", defaultDataDir, "data directory (indexes + blobs)")
	life = fs.String("for", "",
		"how long to log every request with its time, e.g. 10m (at most 24h), or off")
	return fs, dataDir, life
}

// runSetDebug backs `server --set-debug`: it turns request debugging on
// for a while or off, and prints its state.
func runSetDebug(args []string) int {
	fs, dataDir, life := setDebugFlagSet()
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := debugPath(*dataDir)
	switch value := strings.TrimSpace(*life); value {
	case "":
	case "off":
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	default:
		span, err := time.ParseDuration(value)
		if err != nil || span <= 0 || span > debugMax {
			fmt.Fprintln(os.Stderr, "debug takes a time up to 24h, such as 10m, or off")
			return 2
		}
		data, _ := json.Marshal(debugSwitch{Until: time.Now().Add(span).UTC()})
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if until := readDebugUntil(*dataDir); time.Now().Before(until) {
		fmt.Printf("debug on until %s: each request is logged with its time "+
			"(wcp admin log -f shows them)\n", until.Local().Format("15:04"))
	} else {
		fmt.Println("debug off")
	}
	return 0
}

// Helpers

// debugOn reports whether request debugging is on, rereading debug.json
// at most every debugRecheck.
func (a *api) debugOn() bool {
	a.debug.mu.Lock()
	defer a.debug.mu.Unlock()
	if time.Since(a.debug.checked) > debugRecheck {
		a.debug.until = readDebugUntil(a.dataDir)
		a.debug.checked = time.Now()
	}
	return time.Now().Before(a.debug.until)
}

// logDebug writes one request's line while debugging is on: its route,
// status, sizes and time. Like the rest of the log, it holds no tokens,
// keys or file names, and codes only as the route's {code}.
func (a *api) logDebug(r *http.Request, sw *statusWriter, start time.Time) {
	if !a.debugOn() {
		return
	}
	agent := r.UserAgent()
	if len(agent) > agentMax {
		agent = agent[:agentMax]
	}
	fields := map[string]any{
		"route":  r.Pattern,
		"status": sw.status,
		"in":     r.ContentLength,
		"out":    sw.bytes,
		"ms":     float64(time.Since(start).Microseconds()/100) / 10,
		"ip":     clientIP(r),
		"agent":  agent,
	}
	if user := r.PathValue("user"); user != "" {
		fields["user"] = user
	}
	a.log.Event("debug", fields)
}

func debugPath(dataDir string) string {
	return filepath.Join(dataDir, "debug.json")
}

func readDebugUntil(dataDir string) time.Time {
	data, err := os.ReadFile(debugPath(dataDir))
	if err != nil {
		return time.Time{}
	}
	var state debugSwitch
	if json.Unmarshal(data, &state) != nil {
		return time.Time{}
	}
	return state.Until
}
