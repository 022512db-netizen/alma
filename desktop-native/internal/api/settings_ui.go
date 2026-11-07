package api

import (
	"context"
	"net/url"
)

// The User Interface settings tab's endpoints: the system font list
// (GET /api/system/fonts) and the GTD sidebar's thread labels
// (threadLabelsApiClient).

// UISThreadLabel is a ThreadLabel (src/types/threadLabel.ts).
type UISThreadLabel struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// UISSystemFonts lists the font families the server finds installed.
func (c *Client) UISSystemFonts(ctx context.Context) ([]string, error) {
	var out struct {
		Fonts []string `json:"fonts"`
	}
	err := c.do(ctx, "GET", "/api/system/fonts", nil, &out)
	return out.Fonts, err
}

// UISThreadLabels lists the thread labels in their order.
func (c *Client) UISThreadLabels(ctx context.Context) ([]UISThreadLabel, error) {
	var out []UISThreadLabel
	err := c.do(ctx, "GET", "/api/thread-labels", nil, &out)
	return out, err
}

// UISCreateThreadLabel adds a label.
func (c *Client) UISCreateThreadLabel(ctx context.Context, name, color string) (UISThreadLabel, error) {
	var out UISThreadLabel
	err := c.do(ctx, "POST", "/api/thread-labels", map[string]any{"name": name, "color": color}, &out)
	return out, err
}

// UISUpdateThreadLabel renames or recolors a label.
func (c *Client) UISUpdateThreadLabel(ctx context.Context, id, name, color string) (UISThreadLabel, error) {
	var out UISThreadLabel
	err := c.do(ctx, "PUT", "/api/thread-labels/"+url.PathEscape(id), map[string]any{"name": name, "color": color}, &out)
	return out, err
}

// UISDeleteThreadLabel removes a label.
func (c *Client) UISDeleteThreadLabel(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/api/thread-labels/"+url.PathEscape(id), nil, nil)
}
