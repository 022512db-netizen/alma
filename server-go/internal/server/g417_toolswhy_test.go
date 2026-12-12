package server

import "testing"

func TestG417ToolsKind(t *testing.T) {
	for why, want := range map[string]string{
		"tools: no turn_prompt inputs":                                  "tools: no turn_prompt inputs",
		"tools: settings: open /Users/x/y: denied":                      "tools: settings",
		"tools: cron check: the thread has no title":                    "tools: cron check",
		"tools catalog: plugin tools: a plugin may have tools (Node's)": "tools catalog: plugin tools: a plugin may have tools",
		"tools keys: tools analysis: Node ran its own (Go's fallback)":  "tools keys: tools analysis: Node ran its own",
		"tools keys: tools analysis ran in Node":                        "tools keys: tools analysis ran in Node",
		"tools guide: workspace: /secret/path":                          "tools guide: workspace",
		"tools guide: something quoted from sk-123":                     "tools guide",
		"tools catalog absent":                                          "tools catalog absent",
		"tools keys not answered in Go":                                 "tools keys not answered in Go",
		"tools mcp_secret_tool: not answered":                           "tools",
		"tools: bad":                                                    "tools",
		"tools":                                                         "tools",
	} {
		if got := idleWhyKind(why); got != want {
			t.Errorf("idleWhyKind(%q) = %q, want %q", why, got, want)
		}
	}
}
