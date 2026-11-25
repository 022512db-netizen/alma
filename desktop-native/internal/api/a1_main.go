package api

import (
	"context"
	"net/http"
	"net/url"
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
// hero's suggestion pills (force regenerates them), written in lang, the
// UI language.
func (c *Client) A1ActivitySuggestions(ctx context.Context, force bool, lang string) ([]string, error) {
	path := "/api/activity-recorder/suggestions"
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	if lang != "" {
		q.Set("lang", lang)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out struct {
		Suggestions []string `json:"suggestions"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Suggestions, err
}
