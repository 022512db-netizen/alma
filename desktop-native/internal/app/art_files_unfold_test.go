package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A file opened from a chat folds the explorer for its preview; Files
// brought up again from the dock shows the explorer.
func TestArtFilesTabUnfoldsExplorer(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1"
	s.open, s.contentVisible = true, true
	s.tab = artTabFiles
	s.files.loaded, s.files.wrapLoaded = true, true
	a.artSetExplorerCollapsed(s, true) // ts_fileref / src_resources: a chat's file
	tt := ui.NewTester(a.View, 1280, 900)
	mdSettle(tt)
	if !s.explorerCollapsed {
		t.Fatal("the chat's file preview lost its fold")
	}
	a.artSetTab(artTabDiff)
	mdSettle(tt)
	if err := tt.Click("Files"); err != nil {
		t.Fatal(err)
	}
	mdSettle(tt)
	if s.tab != artTabFiles || s.explorerCollapsed {
		t.Fatalf("Files tab: tab %q, explorer folded %v", s.tab, s.explorerCollapsed)
	}

	// ⌘⌥B reopening the dock onto Files.
	a.artSetExplorerCollapsed(s, true)
	a.artToggle()
	a.artToggle()
	if !s.open || s.explorerCollapsed {
		t.Fatalf("⌘⌥B: open %v, explorer folded %v", s.open, s.explorerCollapsed)
	}
}
