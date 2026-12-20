package api

import (
	"context"
	"net/http"
)

// HostUpdate is a computer's own Alma update (GET /api/update/status), as
// ios-native's DesktopUpdate reads it: what it runs and what its updater
// has found or downloaded.
type HostUpdate struct {
	Version   string `json:"version"`
	Supported bool   `json:"autoUpdateSupported"`
	Status    struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Detail  string `json:"detail"`
		// While downloading: bytes so far, of total, and the speed.
		Transferred int64   `json:"transferred"`
		Total       int64   `json:"total"`
		BPS         float64 `json:"bytesPerSecond"`
	} `json:"autoUpdateStatus"`
}

// HostUpdate reads the computer's update state.
func (c *Client) HostUpdate(ctx context.Context) (*HostUpdate, error) {
	var out HostUpdate
	if err := c.do(ctx, http.MethodGet, "/api/update/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckHostUpdate has the computer look for a new version now:
// update-available, update-not-available, update-downloaded or error.
func (c *Client) CheckHostUpdate(ctx context.Context) (status, message string, err error) {
	var out struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/update/check", map[string]any{}, &out); err != nil {
		return "", "", err
	}
	if out.Status == "" {
		out.Status = "error"
	}
	return out.Status, out.Message, nil
}

// DownloadHostUpdate starts the computer's download; it answers when the
// download is done, so callers run it on its own and follow HostUpdate.
func (c *Client) DownloadHostUpdate(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/api/update/download", map[string]any{}, nil)
}

// InstallHostUpdate restarts the computer's Alma into the downloaded
// update: "installing" when it goes ahead, "not-ready" with nothing
// downloaded; anything else means it asked at that computer instead.
func (c *Client) InstallHostUpdate(ctx context.Context) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/update/install", map[string]any{}, &out); err != nil {
		return "", err
	}
	if out.Status == "" {
		out.Status = "error"
	}
	return out.Status, nil
}
