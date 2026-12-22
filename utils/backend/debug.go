package backend

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"wcp/utils/rtlog"
)

// Agent is sent as each request's User-Agent; the client sets it to
// "wcp/<version>" so a server's debug log shows which build asked.
var Agent = "wcp"

// InboxNote is a server's inbox summary for the signed-in user: how
// many items it holds and the newest one's number.
type InboxNote struct {
	Host   string
	Count  int
	Newest int
}

// lastInbox is the latest InboxNote any reply carried in this process.
var lastInbox struct {
	mu   sync.Mutex
	note InboxNote
}

// pathWords are the path parts a debug line keeps; every other part
// after the user name, such as a code, is written as "…".
var pathWords = map[string]bool{
	"buffer": true, "check": true, "exists": true, "invite": true,
	"join": true, "browser": true, "unlock": true, "forget": true,
	"routes": true, "inbox": true, "requests": true, "keys": true,
}

// debugTransport sets the User-Agent and, while debug logging is on,
// writes each request's steps to the debug log: DNS, connect, TLS,
// sending, the first reply byte, and the whole reply when it is read.
type debugTransport struct {
	base http.RoundTripper
}

// debugBody logs a reply's total time and size once it is read or
// closed.
type debugBody struct {
	io.ReadCloser
	start  time.Time
	fields []any
	bytes  int64
	once   sync.Once
}

// Public functions

// RoundTrip sends req, timing its steps when debug logging is on.
func (t debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", Agent)
	}
	if !rtlog.DebugOn() {
		resp, err := t.base.RoundTrip(req)
		keepInbox(req, resp)
		return resp, err
	}

	start := time.Now()
	var mu sync.Mutex
	fields := []any{"method", req.Method, "host", req.URL.Host, "path", debugPath(req)}
	mark := func(name string, extra ...any) {
		mu.Lock()
		fields = append(fields, name, rtlog.Ms(start))
		fields = append(fields, extra...)
		mu.Unlock()
	}
	trace := &httptrace.ClientTrace{
		DNSDone: func(httptrace.DNSDoneInfo) { mark("dns_ms") },
		ConnectDone: func(_, _ string, err error) {
			if err != nil {
				mark("connect_failed_ms")
				return
			}
			mark("connect_ms")
		},
		TLSHandshakeDone: func(tls.ConnectionState, error) { mark("tls_ms") },
		GotConn: func(info httptrace.GotConnInfo) {
			mark("conn_ms", "reused", info.Reused)
		},
		WroteRequest:         func(httptrace.WroteRequestInfo) { mark("sent_ms") },
		GotFirstResponseByte: func() { mark("first_byte_ms") },
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := t.base.RoundTrip(req)

	mu.Lock()
	defer mu.Unlock()
	if req.ContentLength > 0 {
		fields = append(fields, "sent_bytes", req.ContentLength)
	}
	if err != nil {
		rtlog.Debug("http", append(fields, "ms", rtlog.Ms(start), "error", err.Error())...)
		return nil, err
	}
	keepInbox(req, resp)
	fields = append(fields, "status", resp.StatusCode)
	resp.Body = &debugBody{ReadCloser: resp.Body, start: start, fields: fields}
	return resp, nil
}

// LastInbox returns the latest inbox summary a reply carried, with an
// empty Host when none did.
func LastInbox() InboxNote {
	lastInbox.mu.Lock()
	defer lastInbox.mu.Unlock()
	return lastInbox.note
}

// Read counts the reply's bytes and logs it at the end.
func (b *debugBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.bytes += int64(n)
	if err != nil {
		b.log()
	}
	return n, err
}

// Close logs the reply if Read did not.
func (b *debugBody) Close() error {
	b.log()
	return b.ReadCloser.Close()
}

// Helpers

func (b *debugBody) log() {
	b.once.Do(func() {
		rtlog.Debug("http", append(b.fields, "ms", rtlog.Ms(b.start), "bytes", b.bytes)...)
	})
}

// keepInbox records resp's inbox summary, when it carries one.
func keepInbox(req *http.Request, resp *http.Response) {
	if resp == nil {
		return
	}
	var note InboxNote
	value := resp.Header.Get("X-Wcp-Inbox")
	if _, err := fmt.Sscanf(value, "%d %d", &note.Count, &note.Newest); err != nil {
		return
	}
	note.Host = req.URL.Scheme + "://" + req.URL.Host
	lastInbox.mu.Lock()
	lastInbox.note = note
	lastInbox.mu.Unlock()
}

// debugPath is req's path with codes and other values hidden.
func debugPath(req *http.Request) string {
	parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
	for i := 1; i < len(parts); i++ {
		if !pathWords[parts[i]] {
			parts[i] = "…"
		}
	}
	return "/" + strings.Join(parts, "/")
}
