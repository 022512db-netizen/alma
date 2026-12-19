package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Settings → Projects → Advanced → Worktree folder: the search finds it and
// opens the fold; the field shows the default; the picker's folder is saved
// as general.worktreesDir (X: @lingran7031).
func TestSettingsWorktreesDir(t *testing.T) {
	sh := newSettingsHarness(t, "general", 1200)
	sh.frames(20)
	sh.tt.Key(0, ui.KeySlash)
	sh.frames(2)
	sh.tt.Type("worktree folder")
	sh.frames(10)
	if len(sh.a.sw.srch.hits) == 0 || sh.a.sw.srch.hits[0].title != "Worktree folder" {
		t.Fatalf("hits for worktree folder: %q", sh.tt.Texts())
	}
	sh.tt.Key(0, ui.KeyEnter)
	sh.frames(10)
	if sh.a.sw.tab != "workspace" || a2Anc.id != "settings-workspace-worktrees-dir" {
		t.Fatalf("tab %q anchor %q", sh.a.sw.tab, a2Anc.id)
	}
	if !sh.tt.HasText("Worktree folder") {
		t.Fatalf("Advanced didn't open on the row: %q", sh.tt.Texts())
	}
	wtdShot(t, sh.tt, "settings-worktrees-dir")
	if def := sh.a.wsWorktreesDirDefault(); filepath.Base(def) != "worktrees" || !filepath.IsAbs(def) {
		t.Errorf("placeholder %q", def)
	}
	picked := filepath.Join(t.TempDir(), "big", "worktrees")
	d1HdsPickHook = func() string { return picked }
	t.Cleanup(func() { d1HdsPickHook = nil })
	before := sh.putCount()
	sh.click(t, "Choose folder…")
	sh.frames(3)
	if got := sh.a.sw.str(wsWorktreesDirPath); got != picked {
		t.Fatalf("setting %q, want %q", got, picked)
	}
	wtdShot(t, sh.tt, "settings-worktrees-dir-picked")
	sh.waitPut(t, before+1)
	sh.mu.Lock()
	last := sh.puts[len(sh.puts)-1]
	sh.mu.Unlock()
	g, _ := last["general"].(map[string]any)
	if g["worktreesDir"] != picked {
		t.Errorf("saved %v", last)
	}
}

// wtdShot writes the window to $ALMA_E2E_SHOTS/name.png, if set.
func wtdShot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ALMA_E2E_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
