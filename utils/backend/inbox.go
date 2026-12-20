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
	"net/url"
	"strings"
	"time"
)

// ErrKeysExist means the user's post keys were already set, by another
// device in the meantime.
var ErrKeysExist = errors.New("backend: post keys are already set")

// PostKeys is a user's key pair for posts, as the server keeps it.
type PostKeys struct {
	Public        string `json:"public"`
	SealedPrivate string `json:"sealed_private"`
}

// InboxRow is one inbox item as the server lists it.
type InboxRow struct {
	ID     string    `json:"id"`
	From   string    `json:"from"`
	Label  string    `json:"label"`
	Size   int64     `json:"size"`
	SentAt time.Time `json:"sent_at"`
}

// Public functions

// GetPostKeys fetches user's post keys, asked by asker with asker's
// token; ErrNotFound when user has none yet.
func GetPostKeys(ctx context.Context, host, asker, token, user string) (PostKeys, error) {
	u := fmt.Sprintf("%s/%s/keys?as=%s", strings.TrimSuffix(host, "/"), user,
		url.QueryEscape(asker))
	raw, err := getWcpHost(ctx, u, token)
	if err != nil {
		return PostKeys{}, err
	}
	var keys PostKeys
	if err := json.Unmarshal(raw, &keys); err != nil {
		return PostKeys{}, fmt.Errorf("backend: parsing keys: %w", err)
	}
	return keys, nil
}

// SetPostKeys stores user's post keys; ErrKeysExist if already set.
func SetPostKeys(ctx context.Context, host, user, token string, keys PostKeys) error {
	body, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/%s/keys", strings.TrimSuffix(host, "/"), user)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("backend: %w", err)
	}
	setToken(req, token)
	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return requestError("wcp-host keys request", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	switch {
	case resp.StatusCode == http.StatusConflict:
		return ErrKeysExist
	case resp.StatusCode == http.StatusMethodNotAllowed:
		return fmt.Errorf("backend: this server is older than wcp post; update it first")
	case resp.StatusCode >= 400:
		return fmt.Errorf("backend: setting keys failed (%d): %s",
			resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

// PostWcpHost puts a sealed item in to's inbox as from, returning its
// inbox number.
func PostWcpHost(
	ctx context.Context, host, from, token, to, label string, data []byte,
) (string, error) {
	buf := &bytes.Buffer{}
	w := multipart.NewWriter(buf)
	if err := w.WriteField("label", label); err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}
	fw, err := w.CreateFormFile("data", "upload")
	if err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}
	fw.Write(data)
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}

	u := fmt.Sprintf("%s/%s/inbox?from=%s", strings.TrimSuffix(host, "/"), to,
		url.QueryEscape(from))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, buf)
	if err != nil {
		return "", fmt.Errorf("backend: %w", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	setToken(req, token)
	resp, err := client(UploadMaxTime).Do(req)
	if err != nil {
		return "", requestError("wcp-host post request", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	reply := strings.TrimSpace(string(raw))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("backend: post failed (%d): %s", resp.StatusCode, reply)
	}
	return reply, nil
}

// ListInbox fetches user's inbox, oldest first.
func ListInbox(ctx context.Context, host, user, token string) ([]InboxRow, error) {
	u := fmt.Sprintf("%s/%s/inbox", strings.TrimSuffix(host, "/"), user)
	raw, err := getWcpHost(ctx, u, token)
	if err != nil {
		return nil, err
	}
	var rows []InboxRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("backend: parsing inbox: %w", err)
	}
	return rows, nil
}

// GetInboxItem fetches one inbox item's sealed body.
func GetInboxItem(ctx context.Context, host, user, token, id string) ([]byte, error) {
	u := fmt.Sprintf("%s/%s/inbox/%s", strings.TrimSuffix(host, "/"), user, id)
	return getWcpHost(ctx, u, token)
}
