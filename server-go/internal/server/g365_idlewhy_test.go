package server

import "testing"

func TestG365IdleWhyKind(t *testing.T) {
	for why, want := range map[string]string{
		"off (ALMA_GO_IDLE_TURN)":                         "off",
		"the send has attachments":                        "send shape",
		`model "gpt-x" not provider:model`:                "model id",
		"tools mcp_secret_tool: not answered":             "tools",
		"tools: bad":                                      "tools",
		"prompt system: odd":                              "prompt",
		"prompt refs: x/y: secret":                        "prompt refs",
		"prompt guide not answered in Go":                 "prompt guide not answered in Go",
		"QuickChat context: open /x/y: denied":            "quick chat",
		"no workspace path (ALMA_NODE_SESSION_WORKSPACE)": "no workspace path",
		idleAutoWorktree + ", thread row":                 "auto worktree",
		"turn_run: a remote workspace":                    "turn run: a remote workspace",
		"turn_run: system (frame: x/y@z); toolShell (no)": "turn run: system, toolShell",
		"turn_run: a.b (x)":                               "turn run",
		"thread row: sql: no rows":                        "thread row",
		"settings: unexpected end of JSON input":          "settings",
		"Node owns the MCP connections":                   "Node owns the MCP connections",
		"stopped during prepare":                          "stopped during prepare",
		"something a user typed: secret":                  "",
		"":                                                "",
	} {
		if got := idleWhyKind(why); got != want {
			t.Errorf("idleWhyKind(%q) = %q, want %q", why, got, want)
		}
	}
}
