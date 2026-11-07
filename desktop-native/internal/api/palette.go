package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// The command palette's project files and the more menu's prompt apps
// (workspaceApiClient.ts, promptAppsApiClient.ts).

// PalFileNode is FileTreeNode: a file or a directory with its children.
type PalFileNode struct {
	Name     string        `json:"name"`
	Path     string        `json:"path"`
	Type     string        `json:"type"` // file | directory
	Children []PalFileNode `json:"children,omitempty"`
}

// PalWorkspaceFiles is GET /api/workspaces/:id/files.
type PalWorkspaceFiles struct {
	Files         []PalFileNode `json:"files"`
	WorkspacePath string        `json:"workspacePath"`
}

// PalWorkspaceFiles lists a workspace's file tree, as the workspace dock
// loads it.
func (c *Client) PalWorkspaceFiles(ctx context.Context, id string, showHidden bool) (*PalWorkspaceFiles, error) {
	path := "/api/workspaces/" + url.PathEscape(id) + "/files"
	if showHidden {
		path += "?showHiddenFiles=true"
	}
	var out PalWorkspaceFiles
	if err := c.do(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PalPromptApp is the part of PromptApp the menus and shortcuts read.
type PalPromptApp struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Icon         *string `json:"icon"`
	Enabled      bool    `json:"enabled"`
	Shortcut     *string `json:"shortcut"`
	WindowWidth  *int    `json:"windowWidth"`
	WindowHeight *int    `json:"windowHeight"`
	SortOrder    float64 `json:"sortOrder"`
}

// PalPromptApps is GET /api/prompt-apps.
func (c *Client) PalPromptApps(ctx context.Context) ([]PalPromptApp, error) {
	var out []PalPromptApp
	if err := c.do(ctx, "GET", "/api/prompt-apps", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PalActivityDigest is GET /api/activity-recorder/digest, the tray's
// "Show recent activity digest": markdown, or a 503 while the activity
// store is not initialized.
func (c *Client) PalActivityDigest(ctx context.Context, lookbackMin, maxAnalyzed int) (string, error) {
	path := "/api/activity-recorder/digest?lookbackMin=" + strconv.Itoa(lookbackMin) + "&maxAnalyzed=" + strconv.Itoa(maxAnalyzed)
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &Error{Status: resp.StatusCode, Message: strings.TrimSpace(string(b))}
	}
	return string(b), nil
}
