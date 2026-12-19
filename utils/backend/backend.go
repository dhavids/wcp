// Package backend holds the HTTP plumbing shared by the wcp-host client:
// timeouts, a plain GET for full URLs, and the client constructor.
package backend

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

const (
	// ConnectTimeout bounds TCP/TLS connection setup only.
	ConnectTimeout = 10 * time.Second
	// RetrieveMaxTime bounds a whole retrieval.
	RetrieveMaxTime = 30 * time.Second
	// UploadMaxTime bounds a whole upload.
	UploadMaxTime = 300 * time.Second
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

	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("backend: retrieval request: %w", err)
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
func client(maxTime time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: ConnectTimeout}
	return &http.Client{
		Timeout: maxTime,
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
		},
	}
}
