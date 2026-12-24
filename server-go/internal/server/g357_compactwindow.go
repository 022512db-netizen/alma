package server

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/acphost"
	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/providers"
)

// gaugeCompactWindow (G357) is acpCompactWindowFor: for a Claude Code ACP
// provider, the window its agent compacts at on its own when that is under
// the context window, else 0 (Node's undefined: no compactWindow). The
// gauge marks it, so a 1M window held to 500K says so. why is a fixed
// phrase when Node has to answer.
func (s *Server) gaugeCompactWindow(ctx context.Context, db *sql.DB, threadID, providerID, modelID string, contextWindow float64) (float64, string) {
	row, err := providers.ByID(ctx, db, providerID)
	if err != nil {
		return 0, "provider row"
	}
	if row == nil {
		return 0, ""
	}
	if t, _ := row.Val("type").(string); t != "acp" { // provider?.type !== 'acp'
		return 0, ""
	}
	var command string
	switch v := row.Val("acpCommand").(type) {
	case nil:
	case string:
		command = v
	default:
		return 0, "an ACP command that is not a string"
	}
	var args []string
	switch v := row.Val("acpArgs").(type) {
	case nil:
	case []any:
		for _, a := range v {
			a, ok := a.(string)
			if !ok {
				return 0, "ACP args that are not strings"
			}
			args = append(args, a)
		}
	default:
		return 0, "ACP args that are not a list"
	}
	if !acpsession.IsClaudeCodeAcp(command, args) {
		return 0, ""
	}
	// A window set on the chat or the model is the one the agent is given, over
	// the user's own settings (ClaudeCodeSessionMeta), and it is contextWindow.
	if acphost.UserContextWindow(providers.ForChat(ctx, db, threadID, row, providerID, modelID), modelID) != 0 {
		return 0, ""
	}
	home := s.nodeHome()
	if home == "" {
		return 0, "no home for Claude Code settings"
	}
	w, ok, sure := acpsession.ClaudeCodeAutoCompactWindow(modelID, s.nodeGetenvOS(), home)
	if !sure {
		return 0, "a model id JS lowercases otherwise"
	}
	if !ok || !(contextWindow > 0) || float64(w) >= contextWindow {
		return 0, ""
	}
	return float64(w), ""
}
