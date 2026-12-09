package app

import "testing"

// Settings → Projects → "Clean up finished worktrees" (Discord: Lifesign):
// off by default, saved at once under general, next to Auto Worktree.
func TestAutoCleanupWorktreesSetting(t *testing.T) {
	a := &App{}
	a.sw.begin(map[string]any{})
	if a.wsAutoCleanupWorktrees() {
		t.Fatal("on by default")
	}
	a.wsSaveGeneral("autoWorktreeAll", true)
	a.wsSaveGeneral("autoCleanupWorktrees", true)
	if !a.wsAutoCleanupWorktrees() || !a.sw.on("general.autoCleanupWorktrees") {
		t.Fatal("switching it on did not reach the settings tree")
	}
	if !a.wsAutoWorktreeAll() {
		t.Fatal("saving it lost Auto Worktree")
	}
	a.wsSaveGeneral("autoCleanupWorktrees", false)
	if a.wsAutoCleanupWorktrees() {
		t.Fatal("switching it off did not stick")
	}
}
