package herdr

// The agent a new herdr chat opens when the task names none: the user's
// coding agent (Settings → chat.coderAgentProviderId), as
// electron/herdr/default-agent.ts and defaultAgentOf in
// electron/herdr/index.ts. Any read or shape that would throw in Node means
// Claude Code.

import (
	"context"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

var (
	acpExeSuffix = regexp.MustCompile(`(?i)\.(cmd|exe|ps1)$`)
	acpScope     = regexp.MustCompile(`^@[^/]+/`)
	acpVersion   = regexp.MustCompile(`@[^@]*$`)
)

// acpBase is default-agent.ts's base(): the command's last path part,
// without a Windows launcher suffix, lower-cased.
func acpBase(cmd string) string {
	t := jsTrim(cmd)
	if i := strings.LastIndexAny(t, `\/`); i >= 0 {
		t = t[i+1:]
	}
	return strings.ToLower(acpExeSuffix.ReplaceAllString(t, ""))
}

// herdrAgentForAcpCommand is the herdr agent an ACP command runs, or "".
func herdrAgentForAcpCommand(command string, args []string) string {
	for _, raw := range append([]string{command}, args...) {
		w := acpBase(raw)
		if w == "" {
			continue
		}
		name := acpVersion.ReplaceAllString(acpScope.ReplaceAllString(w, ""), "")
		switch name {
		case "codex", "codex-acp":
			return "codex"
		case "claude", "claude-code-acp", "acp-extension-claude", "claude-agent-acp":
			return "claude"
		case "pi", "pi-acp":
			return "pi"
		}
	}
	return ""
}

// acpRowAgent is the herdr agent an ACP provider row runs; ok=false where
// Node's spread or trim would throw (defaultAgentOf then says Claude Code).
func acpRowAgent(row *jsonx.Object) (string, bool) {
	command := ""
	switch c := row.Val("acpCommand").(type) {
	case nil:
	case string:
		command = c
	default:
		return "", false
	}
	var args []string
	switch a := row.Val("acpArgs").(type) {
	case nil:
	case string:
		// [...'str'] spreads characters: none is an agent's name.
	case []any:
		for _, v := range a {
			s, ok := v.(string)
			if !ok {
				return "", false
			}
			args = append(args, s)
		}
	default:
		return "", false
	}
	return herdrAgentForAcpCommand(command, args), true
}

// defaultAgent is defaultAgentOf(options) with server.ts's defaultAgent.
func (s *Service) defaultAgent(ctx context.Context) string {
	if s.DB == nil || s.DB() == nil {
		return "claude"
	}
	db := s.DB()
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw); err != nil {
		return "claude" // no row: {}; a failed read throws
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return "claude"
	}
	settings, ok := jsonx.AsObject(v)
	if !ok {
		return "claude"
	}
	chat, _ := jsonx.AsObject(settings.Val("chat"))
	if chat == nil {
		return "claude"
	}
	sel, ok := chat.Val("coderAgentProviderId").(string)
	if !ok {
		return "claude" // undefined/null, or a value whose .trim throws
	}
	id := jsTrim(sel)
	if id == "" || id == "__auto__" || id == "__claude_code__" || id == "__builtin__" {
		return "claude"
	}
	row, err := providers.ByID(ctx, db, id)
	if err != nil || row == nil {
		return "claude"
	}
	if t, _ := row.Val("type").(string); t != "acp" {
		return "claude"
	}
	agent, ok := acpRowAgent(row)
	if !ok || agent == "" {
		return "claude"
	}
	return agent
}
