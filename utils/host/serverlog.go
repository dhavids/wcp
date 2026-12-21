package host

import (
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"wcp/utils/rtlog"
)

// serverLogName is the request log's file name in the data directory.
const serverLogName = "server.log"

// statusWriter records the status and body size a handler sent.
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

// Public functions

// StopLog writes that the server in dataDir stopped and its pending
// tallies, for a server about to exit.
func StopLog(dataDir string) {
	rtlog.FlushServers()
	openServerLog(dataDir).Event("stopped", nil)
}

// WriteHeader records status before sending it.
func (s *statusWriter) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// Write counts the bytes sent.
func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// Helpers

// openServerLog returns dataDir's request log.
func openServerLog(dataDir string) *rtlog.ServerLog {
	return rtlog.OpenServer(filepath.Join(dataDir, serverLogName))
}

// flushOnStop logs the stop and exits cleanly on Ctrl+C or SIGTERM.
func flushOnStop(dataDir string) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		StopLog(dataDir)
		os.Exit(0)
	}()
}

// flushTalliesEvery writes due tallies once a minute, so a quiet server
// still logs its last window.
func flushTalliesEvery(log *rtlog.ServerLog) {
	for range time.Tick(time.Minute) {
		log.FlushExpired()
	}
}

// logRequests logs each request by what it did: routine reads are
// tallied, account changes and failures are written one by one. It
// never logs tokens, keys, PINs or file names. Successful uploads are
// logged by handleUpload, which knows the mode and code.
func (a *api) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		a.logRequest(r, sw)
		a.logDebug(r, sw, start)
	})
}

// logRequest writes or tallies one finished request.
func (a *api) logRequest(r *http.Request, sw *statusWriter) {
	event, routine := requestEvent(r)
	// An empty buffer is the normal answer to a pull, not a failure
	ok := sw.status < 400 || event == "buffer.get" && sw.status == http.StatusNotFound
	fields := map[string]any{"ip": clientIP(r), "status": sw.status}
	if user := r.PathValue("user"); user != "" {
		fields["user"] = user
	}
	if sw.status == http.StatusTooManyRequests {
		a.log.Event("blocked", fields)
		return
	}
	switch {
	case event == "":
	case routine:
		if ok {
			fields["bytes"] = sw.bytes
		}
		user, _ := fields["user"].(string)
		a.log.Tally(event, user, ok, fields)
	case event == "upload" && ok:
	case ok:
		a.log.Event(event, fields)
	default:
		a.log.Event(event+".failed", fields)
	}
}

// requestEvent names r's event, and whether it is routine enough to
// tally; "" for the page and its files.
func requestEvent(r *http.Request) (event string, routine bool) {
	pattern := strings.TrimPrefix(strings.TrimPrefix(r.Pattern, "GET "), "POST ")
	switch pattern {
	case "/upload":
		return "upload", false
	case "/{user}/buffer":
		return "buffer.get", true
	case "/{user}/check":
		return "check", true
	case "/{user}/exists":
		return "signin.check", true
	case "/{user}/{code}":
		if wantsPage(r) {
			return "", false
		}
		return "fetch", true
	case "/{user}/invite":
		return "invite", false
	case "/{user}/join/{code}":
		return "join", false
	case "/{user}/browser":
		return "browser.add", false
	case "/{user}/browser/unlock":
		return "browser.unlock", false
	case "/{user}/browser/forget":
		return "browser.forget", false
	}
	return "", false
}

// logUpload records a stored upload: buffer pushes are tallied, other
// uploads are written with their code.
func (a *api) logUpload(r *http.Request, user, mode, code string, size int64) {
	if mode == "buffer" {
		a.log.Tally("buffer.put", user, true, map[string]any{"bytes": size})
		return
	}
	if mode == "web" || mode == "once" {
		mode, code = "share", "s…"
	}
	a.log.Event("upload", map[string]any{
		"ip": clientIP(r), "user": user, "mode": mode, "code": code, "bytes": size,
	})
}
