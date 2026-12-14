package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
)

// Workspace is a project (src/services/workspaceApiClient.ts Workspace).
type Workspace struct {
	ID                string  `json:"id"`
	Path              string  `json:"path"`
	Name              string  `json:"name"`
	Icon              *string `json:"icon,omitempty"`
	RemoteHostID      *string `json:"remoteHostId,omitempty"`
	IsTemporary       bool    `json:"isTemporary"`
	ShowInList        bool    `json:"showInList"`
	IsWorktree        bool    `json:"isWorktree,omitempty"`
	ParentWorkspaceID *string `json:"parentWorkspaceId,omitempty"`
	WorktreeBranch    *string `json:"worktreeBranch,omitempty"`
	PRNumber          *int    `json:"prNumber,omitempty"`
	PRState           *string `json:"prState,omitempty"`
	IsDefault         bool    `json:"isDefault,omitempty"`
	ArchivedAt        *string `json:"archivedAt,omitempty"`
	ProjectCard       *string `json:"projectCard,omitempty"`
	// AdditionalPaths is the more folders the project spans, a JSON array
	// (electron/projectFolders.ts); see Folders.
	AdditionalPaths *string `json:"additionalPaths,omitempty"`
	ThreadCount     int     `json:"threadCount,omitempty"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

// Workspaces lists projects (GET /api/workspaces).
func (c *Client) Workspaces(ctx context.Context, includeWorktrees, includeArchived bool) ([]Workspace, error) {
	q := url.Values{}
	if includeWorktrees {
		q.Set("includeWorktrees", "true")
	}
	if includeArchived {
		q.Set("includeArchived", "true")
	}
	p := "/api/workspaces"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var out []Workspace
	return out, c.do(ctx, http.MethodGet, p, nil, &out)
}

// CreateWorkspace adds a project for a folder.
func (c *Client) CreateWorkspace(ctx context.Context, path, name string) (*Workspace, error) {
	var out Workspace
	return &out, c.do(ctx, http.MethodPost, "/api/workspaces", map[string]any{"path": path, "name": name}, &out)
}

// CreateSessionWorkspace provisions a hidden per-chat date folder
// (<sessionRoot>/<YYYY-MM-DD>/<slug>/{outputs,work,tmp}) for an uncategorized chat.
func (c *Client) CreateSessionWorkspace(ctx context.Context, name, slug string) (*Workspace, error) {
	body := map[string]any{}
	if name != "" {
		body["name"] = name
	}
	if slug != "" {
		body["slug"] = slug
	}
	var out Workspace
	return &out, c.do(ctx, http.MethodPost, "/api/workspaces/session", body, &out)
}

// MadeProject is POST /api/workspaces/:id/make-project's answer: the
// project, how many entries moved to the folder picked and what stayed
// behind (relative to the old folder).
type MadeProject struct {
	Workspace Workspace `json:"workspace"`
	Moved     int       `json:"moved"`
	Left      []string  `json:"left"`
}

// MakeProject turns a chat's own hidden folder (a session or hidden
// temporary workspace) into a listed project named name; with path, the
// folder's files move there first.
func (c *Client) MakeProject(ctx context.Context, id, name, path string) (*MadeProject, error) {
	body := map[string]any{"name": name}
	if path != "" {
		body["path"] = path
	}
	var out MadeProject
	return &out, c.do(ctx, http.MethodPost, "/api/workspaces/"+url.PathEscape(id)+"/make-project", body, &out)
}

// DeleteWorkspace deletes a project, keeping its threads.
func (c *Client) DeleteWorkspace(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/workspaces/"+url.PathEscape(id), nil, nil)
}

// ThreadLabel is a GTD label (src/types/threadLabel.ts).
type ThreadLabel struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Color     string  `json:"color"`
	SortOrder float64 `json:"sortOrder"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// ThreadLabels lists the labels in their order.
func (c *Client) ThreadLabels(ctx context.Context) ([]ThreadLabel, error) {
	var out []ThreadLabel
	return out, c.do(ctx, http.MethodGet, "/api/thread-labels", nil, &out)
}

// CreateThreadLabel adds a label.
func (c *Client) CreateThreadLabel(ctx context.Context, name, color string) (*ThreadLabel, error) {
	var out ThreadLabel
	return &out, c.do(ctx, http.MethodPost, "/api/thread-labels", map[string]any{"name": name, "color": color}, &out)
}

// UpdateThreadLabel patches a label (name, color, sortOrder).
func (c *Client) UpdateThreadLabel(ctx context.Context, id string, patch map[string]any) (*ThreadLabel, error) {
	var out ThreadLabel
	return &out, c.do(ctx, http.MethodPut, "/api/thread-labels/"+url.PathEscape(id), patch, &out)
}

// DeleteThreadLabel deletes a label.
func (c *Client) DeleteThreadLabel(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/thread-labels/"+url.PathEscape(id), nil, nil)
}

// ReorderThreadLabels stores the labels' order.
func (c *Client) ReorderThreadLabels(ctx context.Context, ids []string) error {
	return c.do(ctx, http.MethodPut, "/api/thread-labels/reorder", map[string]any{"orderedIds": ids}, nil)
}

// SBBackfillBriefs queues old threads for Alma to read
// (threadBriefApiClient.backfill: POST /api/thread-briefs/backfill).
func (c *Client) SBBackfillBriefs(ctx context.Context, ids []string) (queued, skipped int, err error) {
	var out struct {
		Queued  []string `json:"queued"`
		Skipped []any    `json:"skipped"`
	}
	err = c.do(ctx, http.MethodPost, "/api/thread-briefs/backfill", map[string]any{"threadIds": ids}, &out)
	return len(out.Queued), len(out.Skipped), err
}

// SBShareThread makes a thread a team channel (organizer only).
func (c *Client) SBShareThread(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "/api/team/host/channels/share", map[string]any{"threadId": id}, nil)
}

// SBUnshareThread stops sharing a thread with the team.
func (c *Client) SBUnshareThread(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/team/host/channels/"+url.PathEscape(id), nil, nil)
}

// SBKnownPluginUpdates is the main process's last known plugin update
// snapshot (pluginsApiClient.getKnownUpdates: GET
// /api/plugins/updates/known), counted for the footer badge.
func (c *Client) SBKnownPluginUpdates(ctx context.Context) (int, error) {
	var out struct {
		Updates []any `json:"updates"`
	}
	err := c.do(ctx, http.MethodGet, "/api/plugins/updates/known", nil, &out)
	return len(out.Updates), err
}

// Folders is the project's additional folders, besides Path.
func (w *Workspace) Folders() []string {
	if w == nil || w.AdditionalPaths == nil || *w.AdditionalPaths == "" {
		return nil
	}
	var raw []any
	if json.Unmarshal([]byte(*w.AdditionalPaths), &raw) != nil {
		return nil
	}
	var out []string
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
