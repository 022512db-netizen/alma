package app

import "testing"

// One window, one sidebar width: a remote computer's Alma and this
// computer's herdr share it (pseudoyu: each side kept its own).
func TestRcSidebarWidthShared(t *testing.T) {
	r := New()
	r.settingsTree = map[string]any{}
	k := New()
	k.rc.parent = r
	r.sb.width = 300
	k.sb.width = 240
	k.rcSync()
	if k.sb.width != 300 {
		t.Fatalf("remote side width %v, want the window's 300", k.sb.width)
	}
	k.sbSaveWidth(340)
	if r.sb.width != 340 || r.sb.widthSaved != 340 {
		t.Fatalf("this computer's width %v/%v, want 340", r.sb.width, r.sb.widthSaved)
	}
	u, _ := r.settingsTree["ui"].(map[string]any)
	if u["sidebarWidth"] != float32(340) {
		t.Fatalf("saved %v, want 340 under this computer's settings", u["sidebarWidth"])
	}
	k.sb.resizing = true
	r.sb.width = 200
	k.rcSync()
	if k.sb.width != 340 {
		t.Fatalf("a drag in progress was overwritten: %v", k.sb.width)
	}
}
