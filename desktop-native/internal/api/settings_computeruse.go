package api

import (
	"context"
	"net/http"
	"net/url"
)

// The Computer Use settings endpoints (ComputerUseSettings.tsx's cuFetch).

// CUStatus is GET /api/computer-use/status.
type CUStatus struct {
	Available  bool    `json:"available"`
	HelperPath *string `json:"helper_path"`
	Platform   string  `json:"platform"`
}

// CUPermissions is GET /api/computer-use/permissions.
type CUPermissions struct {
	Accessibility   bool `json:"accessibility"`
	ScreenRecording bool `json:"screen_recording"`
	FocusGuard      *struct {
		Armed       bool `json:"armed"`
		ArmFailures int  `json:"arm_failures"`
	} `json:"focus_guard"`
}

// CUPing is GET /api/computer-use/ping.
type CUPing struct {
	Pong    bool    `json:"pong"`
	Version string  `json:"version"`
	UptimeS float64 `json:"uptime_s"`
}

// CUApproval is one of GET /api/computer-use/approvals.
type CUApproval struct {
	BundleID   string  `json:"bundleId"`
	AppName    *string `json:"appName"`
	ApprovedAt *string `json:"approvedAt"`
	RevokedAt  *string `json:"revokedAt"`
	UseCount   int     `json:"useCount"`
	LastUsedAt *string `json:"lastUsedAt"`
}

func (c *Client) CUStatus(ctx context.Context) (*CUStatus, error) {
	var out CUStatus
	return &out, c.do(ctx, http.MethodGet, "/api/computer-use/status", nil, &out)
}

func (c *Client) CUPermissions(ctx context.Context) (*CUPermissions, error) {
	var out CUPermissions
	return &out, c.do(ctx, http.MethodGet, "/api/computer-use/permissions", nil, &out)
}

func (c *Client) CUPing(ctx context.Context) (*CUPing, error) {
	var out CUPing
	return &out, c.do(ctx, http.MethodGet, "/api/computer-use/ping", nil, &out)
}

func (c *Client) CUApprovals(ctx context.Context) ([]CUApproval, error) {
	var out struct {
		Approvals []CUApproval `json:"approvals"`
	}
	err := c.do(ctx, http.MethodGet, "/api/computer-use/approvals", nil, &out)
	return out.Approvals, err
}

// CUGrant is POST /api/computer-use/grant: the helper raises the macOS
// Accessibility prompt.
func (c *Client) CUGrant(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/api/computer-use/grant", nil, nil)
}

// CURevoke is DELETE /api/computer-use/approvals/:bundleId.
func (c *Client) CURevoke(ctx context.Context, bundleID string) error {
	return c.do(ctx, http.MethodDelete, "/api/computer-use/approvals/"+url.PathEscape(bundleID), nil, nil)
}

// CUInvalidatePip is POST /api/pip/invalidate {id}: retires a live
// picture-in-picture panel.
func (c *Client) CUInvalidatePip(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/pip/invalidate", map[string]string{"id": id}, nil)
}
