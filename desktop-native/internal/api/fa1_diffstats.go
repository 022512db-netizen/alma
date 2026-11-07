package api

import (
	"context"
	"net/http"
	"net/url"
)

// ThreadDiffStats is GET /api/threads/:id/diff-stats: the lines the
// thread's Edit and Write calls added and removed (chatApiClient
// getThreadDiffStats, ProjectSidebar's DiffStatsBadge).
func (c *Client) ThreadDiffStats(ctx context.Context, threadID string) (add, del, files int, err error) {
	var out struct {
		Additions    int `json:"additions"`
		Deletions    int `json:"deletions"`
		FilesChanged int `json:"filesChanged"`
	}
	err = c.do(ctx, http.MethodGet, "/api/threads/"+url.PathEscape(threadID)+"/diff-stats", nil, &out)
	return out.Additions, out.Deletions, out.FilesChanged, err
}
