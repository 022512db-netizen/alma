package api

import (
	"context"
	"net/http"
	"net/url"
)

// The browser panel's endpoints: scratch references from a page, the
// browser profiles cookie import offers, browser environments, and the
// PiP stack's items (electron/server.ts, electron/references/api.ts).

// BpScratchInput is POST /api/refs/scratch's body.
type BpScratchInput struct {
	Kind        string         `json:"kind"` // web | text | image | media
	Label       string         `json:"label,omitempty"`
	Payload     map[string]any `json:"payload"`
	ThreadID    string         `json:"threadId,omitempty"`
	WorkspaceID string         `json:"workspaceId,omitempty"`
}

// BpScratch is the created scratch reference (the fields the toast uses).
type BpScratch struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// BpCreateScratch is referencesApiClient.createScratch.
func (c *Client) BpCreateScratch(ctx context.Context, in BpScratchInput) (*BpScratch, error) {
	var out BpScratch
	if err := c.do(ctx, http.MethodPost, "/api/refs/scratch", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BpProfile is an ImportableProfile (chromeProfileImporter.ts).
type BpProfile struct {
	ID                   string `json:"id"`
	Source               string `json:"source"`
	AppName              string `json:"appName"`
	ProfileName          string `json:"profileName"`
	ProfileDirectoryName string `json:"profileDirectoryName"`
	ProfilePath          string `json:"profilePath"`
	RootPath             string `json:"rootPath"`
	HasCookies           bool   `json:"hasCookies"`
	GaiaName             string `json:"gaiaName,omitempty"`
	UserName             string `json:"userName,omitempty"`
}

// BpProfiles is GET /api/iab/profiles: the Chromium profiles on this Mac.
func (c *Client) BpProfiles(ctx context.Context) ([]BpProfile, error) {
	var out struct {
		Profiles []BpProfile `json:"profiles"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/iab/profiles", nil, &out); err != nil {
		return nil, err
	}
	return out.Profiles, nil
}

// BpPipItem is one PiP stack item (pipStack.ts's PipItem).
type BpPipItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // browser | computer
	Label     string `json:"label"`
	ThreadID  string `json:"threadId,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// BpPipState is GET /api/pip/state.
type BpPipState struct {
	Open         bool        `json:"open"`
	ActiveItemID string      `json:"activeItemId"`
	Items        []BpPipItem `json:"items"`
}

// BpPipState reads the server's PiP stack (computer-use items land here).
func (c *Client) BpPipState(ctx context.Context) (*BpPipState, error) {
	var out BpPipState
	if err := c.do(ctx, http.MethodGet, "/api/pip/state", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BpPipFrame is GET /api/pip/frame?item=: a base64 JPEG of the item.
type BpPipFrame struct {
	Success     bool   `json:"success"`
	ImageBase64 string `json:"image_base64"`
	Title       string `json:"title"`
	Error       string `json:"error"`
	Cursor      *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"cursor,omitempty"`
}

// BpPipFrame fetches the latest frame of one PiP item.
func (c *Client) BpPipFrame(ctx context.Context, item string) (*BpPipFrame, error) {
	var out BpPipFrame
	if err := c.do(ctx, http.MethodGet, "/api/pip/frame?item="+url.QueryEscape(item), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// BpPipHide is POST /api/pip/hide (the stack's close button).
func (c *Client) BpPipHide(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/api/pip/hide", map[string]any{}, nil)
}
