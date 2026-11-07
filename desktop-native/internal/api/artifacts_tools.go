package api

// The `@` reference routes the artifacts dock's Mentions tab uses
// (src/services/referencesApiClient.ts): resolve, and a snippet's rename
// and delete.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// ArtRefSurfaceAction is ReferenceSurfaceAction.
type ArtRefSurfaceAction struct {
	LabelKey string         `json:"labelKey"`
	Surface  string         `json:"surface"`
	Params   map[string]any `json:"params,omitempty"`
}

// ArtResolvedRef is ResolvedReference.
type ArtResolvedRef struct {
	URI            string                `json:"uri"`
	Kind           string                `json:"kind"`
	ID             string                `json:"id"`
	Exists         bool                  `json:"exists"`
	Title          string                `json:"title"`
	Subtitle       string                `json:"subtitle,omitempty"`
	Summary        string                `json:"summary,omitempty"`
	Body           string                `json:"body,omitempty"`
	Payload        json.RawMessage       `json:"payload,omitempty"`
	Actions        []string              `json:"actions,omitempty"`
	Nav            json.RawMessage       `json:"nav,omitempty"`
	SurfaceActions []ArtRefSurfaceAction `json:"surfaceActions,omitempty"`
	UpdatedAt      float64               `json:"updatedAt,omitempty"`
}

// ArtRefResolve resolves an alma:// reference.
func (c *Client) ArtRefResolve(ctx context.Context, uri, threadID string, full bool) (*ArtResolvedRef, error) {
	q := url.Values{"uri": {uri}}
	if full {
		q.Set("full", "1")
	}
	if threadID != "" {
		q.Set("threadId", threadID)
	}
	var out ArtResolvedRef
	return &out, c.do(ctx, http.MethodGet, "/api/refs/resolve?"+q.Encode(), nil, &out)
}

// ArtRefRenameSnippet renames a snippet; an empty title clears it.
func (c *Client) ArtRefRenameSnippet(ctx context.Context, id, title string) error {
	var t any
	if title != "" {
		t = title
	}
	return c.do(ctx, http.MethodPatch, "/api/refs/snippets/"+url.PathEscape(id), map[string]any{"title": t}, nil)
}

// ArtRefDeleteSnippet deletes a snippet.
func (c *Client) ArtRefDeleteSnippet(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/refs/snippets/"+url.PathEscape(id), nil, nil)
}
