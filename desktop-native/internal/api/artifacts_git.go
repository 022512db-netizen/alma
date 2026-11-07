package api

import (
	"context"
	"net/http"
)

// ArtWorktreeInfo is the part of GET /api/workspaces/:id the Commit tab's
// PR section needs: whether the workspace is a git worktree and its branch.
type ArtWorktreeInfo struct {
	IsWorktree     bool    `json:"isWorktree"`
	WorktreeBranch *string `json:"worktreeBranch,omitempty"`
}

// ArtWorktree reads the workspace's worktree flag and branch.
func (c *Client) ArtWorktree(ctx context.Context, id string) (*ArtWorktreeInfo, error) {
	var out ArtWorktreeInfo
	return &out, c.do(ctx, http.MethodGet, artWS(id), nil, &out)
}
