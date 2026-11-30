package rearview

import "testing"

func TestToolWaypoint(t *testing.T) {
	for in, want := range map[string]string{
		"Bash": "bash", "MultiEdit": "edit", "TodoWrite": "todo", "bash": "bash", "MAIL": "mail",
		"mcp__github__list": "mcp", "foo__mcp_x": "mcp", "mcp_x": "mcp", "plugin--a": "plugin_tool",
		"alma_x": "plugin_tool", "OpenBrowser": "browser", "iab_click": "browser",
		"ComputerUse": "computer_use", "gen_image": "image", "whatever": "tool", "toString": "",
		"Provider": "provider",
	} {
		if got := ToolWaypoint(in); got != want {
			t.Errorf("ToolWaypoint(%q) = %q, want %q", in, got, want)
		}
	}
}
