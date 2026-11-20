package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// The View menu must not claim a key a keybinding uses: macOS hands a key
// equivalent to the menu first, so Force Reload's ⇧⌘R ran nothing while
// Run Action, bound to the same key, never fired (Discord).
func TestViewMenuLeavesRunActionItsKey(t *testing.T) {
	for _, it := range New().fa6ViewMenu().Submenu {
		if it.Role == mygo.RoleForceReload {
			t.Fatalf("View menu has Force Reload, whose ⇧⌘R is Run Action's")
		}
	}
}
