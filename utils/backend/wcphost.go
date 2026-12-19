// wcphost.go talks to a self-hosted wcp-host server: per-user uploads
// in several modes, retrieval, and the JSON check listing.
package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// WcpHostCheckRow mirrors the server's `wcp check` JSON row shape.
type WcpHostCheckRow struct {
	Code       string    `json:"code"`
	Filename   string    `json:"filename"`
	UploadedAt time.Time `json:"uploaded_at"`
}

// ErrNotFound means the server has no such code (or an empty buffer).
var ErrNotFound = errors.New("backend: not found on the wcp-host server")

// Public functions

// UploadWcpHost posts data to host's wcp-host backend under mode
// ("buffer"/"permanent"/"temp"/"web"), returning the assigned code.
func UploadWcpHost(
	ctx context.Context, host, user, token, mode, filename string, data io.Reader,
) (string, error) {
	body, contentType, err := buildWcpHostUpload(user, mode, filename, data)
	if err != nil {
		return "", err
	}

	url := strings.TrimSuffix(host, "/") + "/upload"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	setToken(req, token)

	resp, err := client(UploadMaxTime).Do(req)
	if err != nil {
		return "", fmt.Errorf("backend: wcp-host upload request: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("backend: reading wcp-host upload reply: %w", err)
	}
	reply := strings.TrimSpace(string(raw))
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		return "", fmt.Errorf(
			"backend: upload too large for %s — a proxy in front of it may cap "+
				"requests (Cloudflare: 100 MiB, about 75 MB once encrypted)", host,
		)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(
			"backend: wcp-host upload failed (%d): %s", resp.StatusCode, reply,
		)
	}
	return reply, nil
}

// RetrieveWcpHost fetches code under user from host. token may be ""
// for a public "S" code.
func RetrieveWcpHost(
	ctx context.Context, host, user, token, code string,
) ([]byte, error) {
	url := strings.TrimSuffix(host, "/") + "/" + user + "/" + code
	return getWcpHost(ctx, url, token)
}

// CreateInvite stores bundle as user's one live invite on host and
// returns its join code.
func CreateInvite(
	ctx context.Context, host, user, token string, bundle []byte,
) (string, error) {
	url := strings.TrimSuffix(host, "/") + "/" + user + "/invite"
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, url, bytes.NewReader(bundle),
	)
	if err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}
	setToken(req, token)

	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return "", fmt.Errorf("backend: wcp-host invite request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("backend: reading wcp-host invite reply: %w", err)
	}
	reply := strings.TrimSpace(string(raw))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(
			"backend: wcp-host invite failed (%d): %s", resp.StatusCode, reply,
		)
	}
	return reply, nil
}

// TakeInvite fetches the join bundle behind code, which the server then
// deletes. ErrNotFound means the code was used, replaced or expired.
func TakeInvite(ctx context.Context, host, user, code string) ([]byte, error) {
	url := strings.TrimSuffix(host, "/") + "/" + user + "/join/" + code
	return getWcpHost(ctx, url, "")
}

// RetrieveWcpHostBuffer fetches user's single buffer slot from
// host — `wcpp`/`wcpv`'s no-code retrieval.
func RetrieveWcpHostBuffer(
	ctx context.Context, host, user, token string,
) ([]byte, error) {
	url := strings.TrimSuffix(host, "/") + "/" + user + "/buffer"
	return getWcpHost(ctx, url, token)
}

// WcpHostUserExists reports whether user exists on host and token is
// theirs.
func WcpHostUserExists(ctx context.Context, host, user, token string) (bool, error) {
	url := strings.TrimSuffix(host, "/") + "/" + user + "/exists"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, fmt.Errorf("backend: %w", err)
	}
	setToken(req, token)

	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return false, fmt.Errorf("backend: wcp-host exists request: %w", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK, nil
}

// CheckWcpHost fetches a `wcp check` listing from host for user.
// mode is "default"/"all"/"range"; from/to are only sent for "range".
func CheckWcpHost(
	ctx context.Context, host, user, token, kind, mode string, from, to int,
) ([]WcpHostCheckRow, error) {
	url := fmt.Sprintf(
		"%s/%s/check?kind=%s&mode=%s", strings.TrimSuffix(host, "/"), user, kind, mode,
	)
	if mode == "range" {
		url += fmt.Sprintf("&from=%d&to=%d", from, to)
	}

	raw, err := getWcpHost(ctx, url, token)
	if err != nil {
		return nil, err
	}
	var rows []WcpHostCheckRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("backend: parsing check response: %w", err)
	}
	return rows, nil
}

// Helpers

func buildWcpHostUpload(
	user, mode, filename string, data io.Reader,
) (*bytes.Buffer, string, error) {
	buf := &bytes.Buffer{}
	w := multipart.NewWriter(buf)

	fields := map[string]string{"user": user, "mode": mode, "filename": filename}
	for field, value := range fields {
		if err := w.WriteField(field, value); err != nil {
			return nil, "", fmt.Errorf("backend: %w", err)
		}
	}
	fw, err := w.CreateFormFile("data", "upload")
	if err != nil {
		return nil, "", fmt.Errorf("backend: %w", err)
	}
	if _, err := io.Copy(fw, data); err != nil {
		return nil, "", fmt.Errorf("backend: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("backend: %w", err)
	}
	return buf, w.FormDataContentType(), nil
}

// setToken adds token as a bearer Authorization header, if set.
func setToken(req *http.Request, token string) {
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
}

// getWcpHost GETs url and returns the raw body, failing on any
// status 400 and above.
func getWcpHost(ctx context.Context, url, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("backend: %w", err)
	}
	setToken(req, token)

	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return nil, fmt.Errorf("backend: wcp-host request: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("backend: reading wcp-host reply: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode >= 400 {
		reply := strings.TrimSpace(string(raw))
		return nil, fmt.Errorf(
			"backend: wcp-host request failed (%d): %s", resp.StatusCode, reply,
		)
	}
	return raw, nil
}
