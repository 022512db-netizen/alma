package api

import (
	"context"
	"errors"
	"net/http"
)

// F2PluginCommands is usePluginCommands' list: every command the plugins
// registered (window.pluginCommands.getAll → getAllCommands), runtime
// context.commands.register calls included, from GET /api/plugins/commands
// (server-patches/plugins-channel.patch). An alma-server without the patch
// routes that path to /api/plugins/:id and answers 404; then the enabled
// plugins' manifest contributes.commands are the closest list.
func (c *Client) F2PluginCommands(ctx context.Context) ([]TkPluginCommand, error) {
	cmds, err := c.BrPlCommands(ctx)
	if err != nil {
		var e *Error
		if errors.As(err, &e) && e.Status == http.StatusNotFound {
			return c.TkPluginCommands(ctx)
		}
		return nil, err
	}
	out := make([]TkPluginCommand, 0, len(cmds))
	for _, cmd := range cmds {
		if cmd.ID == "" {
			continue
		}
		out = append(out, TkPluginCommand{ID: cmd.ID, PluginID: cmd.PluginID, Title: cmd.Title, Description: cmd.Description})
	}
	return out, nil
}

// F2PlCancelProgress is the Cancel of a cancellable withProgress task
// (POST /api/plugins/progress/cancel, plugin UI host v2). ok is false when
// the task already ended or cannot be cancelled.
func (c *Client) F2PlCancelProgress(ctx context.Context, progressID string) (bool, error) {
	var out struct {
		Success bool `json:"success"`
	}
	err := c.do(ctx, http.MethodPost, "/api/plugins/progress/cancel", map[string]any{"progressId": progressID}, &out)
	return out.Success, err
}
