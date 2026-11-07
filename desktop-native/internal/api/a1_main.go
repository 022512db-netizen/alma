package api

import (
	"context"
	"net/http"
)

// A1BacklinkCounts is referencesApiClient.backlinkCounts: how many
// references point at each URI.
func (c *Client) A1BacklinkCounts(ctx context.Context, uris []string) (map[string]int, error) {
	if len(uris) == 0 {
		return map[string]int{}, nil
	}
	var out struct {
		Counts map[string]int `json:"counts"`
	}
	err := c.do(ctx, http.MethodPost, "/api/refs/backlink-counts", map[string]any{"uris": uris}, &out)
	if out.Counts == nil {
		out.Counts = map[string]int{}
	}
	return out.Counts, err
}

// A1ActivitySuggestions is activityRecorderApi.getSuggestions: the new-chat
// hero's suggestion pills (force regenerates them).
func (c *Client) A1ActivitySuggestions(ctx context.Context, force bool) ([]string, error) {
	path := "/api/activity-recorder/suggestions"
	if force {
		path += "?force=1"
	}
	var out struct {
		Suggestions []string `json:"suggestions"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Suggestions, err
}
