package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CloudSyncState is /api/cloud-sync/state.
type CloudSyncState struct {
	Enabled        bool    `json:"enabled"`
	SyncDir        *string `json:"syncDir"`
	LastSnapshotAt any     `json:"lastSnapshotAt"`
}

// CloudSyncState reads whether cloud sync is on and where it writes.
func (c *Client) CloudSyncState(ctx context.Context) (*CloudSyncState, error) {
	var r CloudSyncState
	if err := c.do(ctx, "GET", "/api/cloud-sync/state", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// CloudSync posts one of disable and push-snapshot.
func (c *Client) CloudSync(ctx context.Context, action string) error {
	return c.do(ctx, "POST", "/api/cloud-sync/"+action, nil, nil)
}

// CloudSyncEnable turns cloud sync on, writing to dir from now on ("" keeps
// the folder it has).
func (c *Client) CloudSyncEnable(ctx context.Context, dir string) error {
	body := map[string]any{}
	if dir != "" {
		body["syncDir"] = dir
	}
	return c.do(ctx, "POST", "/api/cloud-sync/enable", body, nil)
}

// ExportData downloads the backup ZIP holding the include sections.
func (c *Client) ExportData(ctx context.Context, include []string) ([]byte, error) {
	q := url.Values{}
	for _, k := range include {
		q.Add("include", k)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+"/api/data/export?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &Error{Status: resp.StatusCode, Message: strings.TrimSpace(string(data))}
	}
	return data, nil
}

// ImportCount is one section's import result.
type ImportCount struct {
	Imported int `json:"imported"`
	Skipped  int `json:"skipped"`
}

// ImportResults is /api/data/import's results.
type ImportResults struct {
	Providers    ImportCount `json:"providers"`
	Threads      ImportCount `json:"threads"`
	PromptApps   ImportCount `json:"promptApps"`
	Prompts      ImportCount `json:"prompts"`
	Workspaces   ImportCount `json:"workspaces"`
	MCPServers   ImportCount `json:"mcpServers"`
	CustomThemes ImportCount `json:"customThemes"`
	Memories     ImportCount `json:"memories"`
	Settings     struct {
		Imported bool `json:"imported"`
	} `json:"settings"`
}

// ImportData posts a backup ({version, data: {section: …}}).
func (c *Client) ImportData(ctx context.Context, backup map[string]any) (*ImportResults, error) {
	var r struct {
		Results ImportResults `json:"results"`
	}
	if err := c.do(ctx, "POST", "/api/data/import", backup, &r); err != nil {
		return nil, err
	}
	return &r.Results, nil
}

// RearviewStatus is /api/rearview/status.
type RearviewStatus struct {
	Count               int  `json:"count"`
	LastMilestone       int  `json:"lastMilestone"`
	NextMilestone       *int `json:"nextMilestone"`
	PendingMilestoneAck bool `json:"pendingMilestoneAck"`
}

// RearviewEntry is one rearview trail: id, time, kind and mark.
type RearviewEntry struct {
	I string `json:"i"`
	T string `json:"t"`
	C string `json:"c"`
	M string `json:"m"`
}

// RearviewStatus reads how many trails there are.
func (c *Client) RearviewStatus(ctx context.Context) (*RearviewStatus, error) {
	var r RearviewStatus
	if err := c.do(ctx, "GET", "/api/rearview/status", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// RearviewEntries reads the latest limit trails.
func (c *Client) RearviewEntries(ctx context.Context, limit int) ([]RearviewEntry, error) {
	var r struct {
		Entries []RearviewEntry `json:"entries"`
	}
	err := c.do(ctx, "GET", "/api/rearview/entries?limit="+strconv.Itoa(limit), nil, &r)
	return r.Entries, err
}

// RearviewFreeze freezes the trails into a file and returns its path.
func (c *Client) RearviewFreeze(ctx context.Context) (string, error) {
	var r struct {
		Path string `json:"path"`
	}
	err := c.do(ctx, "POST", "/api/rearview/freeze", map[string]any{}, &r)
	return r.Path, err
}

// ConfigDoc is a {config, defaults} endpoint's body, as JSON objects:
// /api/crystal/config and /api/thread-briefs/config.
type ConfigDoc struct {
	Config   map[string]any `json:"config"`
	Defaults map[string]any `json:"defaults"`
}

// GetConfig reads a {config, defaults} endpoint.
func (c *Client) GetConfig(ctx context.Context, path string) (*ConfigDoc, error) {
	var r ConfigDoc
	if err := c.do(ctx, "GET", path, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// PutConfig writes a {config, defaults} endpoint's config and returns
// what the server kept.
func (c *Client) PutConfig(ctx context.Context, path string, cfg map[string]any) (*ConfigDoc, error) {
	var r ConfigDoc
	if err := c.do(ctx, "PUT", path, cfg, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// StorageBytes is GET /api/data/storage: the database's size on disk.
func (c *Client) StorageBytes(ctx context.Context) (int64, error) {
	var r struct {
		Bytes int64 `json:"bytes"`
	}
	if err := c.do(ctx, "GET", "/api/data/storage", nil, &r); err != nil {
		return 0, err
	}
	return r.Bytes, nil
}

// ReclaimSpace is POST /api/data/reclaim: a VACUUM, with the database's
// size before and after.
func (c *Client) ReclaimSpace(ctx context.Context) (before, after int64, err error) {
	var r struct {
		Before int64 `json:"before"`
		After  int64 `json:"after"`
	}
	if err := c.do(ctx, "POST", "/api/data/reclaim", nil, &r); err != nil {
		return 0, 0, err
	}
	return r.Before, r.After, nil
}
