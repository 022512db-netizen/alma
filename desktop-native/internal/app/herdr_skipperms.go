package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// herdrApplySkipPerms passes general.herdrSkipPermissions (off by default)
// to herdr: new Claude Code and Codex agents then start with
// --dangerously-skip-permissions / --dangerously-bypass-approvals-and-sandbox.
func herdrApplySkipPerms(tree map[string]any) {
	g, _ := tree["general"].(map[string]any)
	on, _ := g["herdrSkipPermissions"].(bool)
	herdr.SetSkipPermissions(on)
}
