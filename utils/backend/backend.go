// Package backend holds the HTTP plumbing shared by the wcp-host client:
// timeouts, a plain GET for full URLs, and the client constructor.
package backend

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	// ConnectTimeout bounds TCP/TLS connection setup only.
	ConnectTimeout = 10 * time.Second
	// RetrieveMaxTime bounds a small request: a check, an invite or a
	// buffer pull.
	RetrieveMaxTime = 30 * time.Second
	// DownloadMaxTime bounds fetching a code, as long as an upload, so
	// anything that went up can come back down.
	DownloadMaxTime = 300 * time.Second
	// UploadMaxTime bounds a whole upload.
	UploadMaxTime = 300 * time.Second
	// BufferMaxTime bounds a buffer push, which is useless once stale.
	BufferMaxTime = 30 * time.Second
	// OldInviteLife is how long a join code works on a server too old
	// to say.
	OldInviteLife = 20 * time.Minute
)

var (
	// ErrNoServer means the server's machine answered but no wcp server
	// is listening there.
	ErrNoServer = errors.New("no wcp server is running")

	// ErrUnreachable means the server's machine did not answer at all.
	ErrUnreachable = errors.New("can't reach the server")
)

// Public functions

// Retrieve GETs url and returns the response body plus its
// Content-Type — a plain (unencrypted) retrieval needs that to decide
// whether to print the body or save it, since it carries no wcp-name
// header (that's only added when encrypting). Fails on any status 400
// and above.
func Retrieve(
	ctx context.Context, url string,
) (body []byte, contentType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("backend: building request: %w", err)
	}

	resp, err := client(DownloadMaxTime).Do(req)
	if err != nil {
		return nil, "", requestError("retrieval request", err)
	}
	defer resp.Body.Close()

	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("backend: reading retrieval reply: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf(
			"backend: retrieval failed with status %d", resp.StatusCode,
		)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

// Helpers

// client builds an http.Client whose connect phase is capped by
// ConnectTimeout and whole-request time by maxTime — curl's
// --connect-timeout and --max-time map onto different knobs in net/http.
// A failed connection becomes ErrNoServer or ErrUnreachable.
func client(maxTime time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: ConnectTimeout}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, addr)
		switch {
		case err == nil:
			return conn, nil
		case connRefused(err):
			return nil, fmt.Errorf("%w at %s — on that machine, start it with "+
				"wcp setup server -d", ErrNoServer, addr)
		case ctx.Err() != nil:
			return nil, err
		default:
			return nil, fmt.Errorf("%w at %s — that machine may be off, or this "+
				"device is not on its tailnet", ErrUnreachable, addr)
		}
	}
	return &http.Client{
		Timeout:   maxTime,
		Transport: debugTransport{&http.Transport{DialContext: dial}},
	}
}

// requestError words a failed request: a connection failure as it is,
// anything else with what was being done.
func requestError(what string, err error) error {
	var urlErr *url.Error
	var nameErr x509.HostnameError
	if errors.As(err, &nameErr) && errors.As(err, &urlErr) {
		return redirectedError(urlErr, nameErr)
	}
	failed := errors.Is(err, ErrNoServer) || errors.Is(err, ErrUnreachable)
	if failed && errors.As(err, &urlErr) {
		return fmt.Errorf("backend: %w", urlErr.Err)
	}
	return fmt.Errorf("backend: %s: %w", what, err)
}

// redirectedError explains a certificate made out to another name: the
// network in between (often a school or work DNS filter) sent the name
// somewhere else, so the request never reached the wcp server.
func redirectedError(urlErr *url.Error, nameErr x509.HostnameError) error {
	host := urlErr.URL
	if u, err := url.Parse(urlErr.URL); err == nil {
		host = u.Hostname()
	}
	other := "another site"
	if names := nameErr.Certificate.DNSNames; len(names) > 0 {
		other = names[0]
	} else if cn := nameErr.Certificate.Subject.CommonName; cn != "" {
		other = cn
	}
	return fmt.Errorf("backend: this network sends %s to %s instead of the wcp "+
		"server (a DNS filter, common on school and work networks); use the "+
		"server's tailnet address, e.g. https://<machine>.<tailnet>.ts.net, "+
		"or another DNS such as 1.1.1.1", host, other)
}
