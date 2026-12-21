package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// UploadLink is one of the user's upload links, as the server lists it.
type UploadLink struct {
	Code     string    `json:"code"`
	Note     string    `json:"note"`
	MaxBytes int64     `json:"max_bytes"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	Used     time.Time `json:"used"`
}

// Public functions

// CreateUploadLink asks the server for a new upload link for user.
func CreateUploadLink(
	ctx context.Context, host, user, token, note string, life time.Duration, maxBytes int64,
) (UploadLink, error) {
	body, err := json.Marshal(map[string]any{
		"note": note, "expires_secs": int64(life.Seconds()), "max_bytes": maxBytes,
	})
	if err != nil {
		return UploadLink{}, err
	}
	u := fmt.Sprintf("%s/%s/requests", strings.TrimSuffix(host, "/"), user)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return UploadLink{}, fmt.Errorf("backend: %w", err)
	}
	setToken(req, token)
	resp, err := client(RetrieveMaxTime).Do(req)
	if err != nil {
		return UploadLink{}, requestError("wcp-host upload link request", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	switch {
	case resp.StatusCode == http.StatusMethodNotAllowed ||
		resp.StatusCode == http.StatusNotFound:
		return UploadLink{}, fmt.Errorf(
			"backend: this server is older than wcp request; update it first")
	case resp.StatusCode >= 400:
		return UploadLink{}, fmt.Errorf("backend: making an upload link failed (%d): %s",
			resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var link UploadLink
	if err := json.Unmarshal(raw, &link); err != nil {
		return UploadLink{}, fmt.Errorf("backend: parsing upload link: %w", err)
	}
	return link, nil
}

// ListUploadLinks fetches user's upload links, newest first.
func ListUploadLinks(
	ctx context.Context, host, user, token string,
) ([]UploadLink, error) {
	u := fmt.Sprintf("%s/%s/requests", strings.TrimSuffix(host, "/"), user)
	raw, err := getWcpHost(ctx, u, token)
	if err != nil {
		return nil, err
	}
	var links []UploadLink
	if err := json.Unmarshal(raw, &links); err != nil {
		return nil, fmt.Errorf("backend: parsing upload links: %w", err)
	}
	return links, nil
}
