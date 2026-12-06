package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// With no project picked, the New Tab menu starts the tab in the active
// tab's workspace, and lists the agents installed there: a WSL
// workspace's, not Windows' (Discord: jym).
func TestHdsNewTabWs(t *testing.T) {
	snap := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "w1", Label: "win"}, {ID: "w2", Label: "wsl"}},
		Panes:      []herdr.Pane{{ID: "p1", WorkspaceID: "w1"}, {ID: "p2", WorkspaceID: "w2"}},
	}
	if w := hdsNewTabWs(snap, nil, "p2"); w == nil || w.ID != "w2" {
		t.Errorf("active tab in w2: %v", w)
	}
	if w := hdsNewTabWs(snap, &snap.Workspaces[0], "p2"); w == nil || w.ID != "w1" {
		t.Errorf("picked project w1: %v", w)
	}
	if w := hdsNewTabWs(snap, nil, "gone"); w == nil || w.ID != "w1" {
		t.Errorf("no active tab: %v", w)
	}
	if w := hdsNewTabWs(herdr.Snapshot{}, nil, ""); w != nil {
		t.Errorf("no workspaces: %v", w)
	}
}

// Settings opens this computer's when the herdr side shows it, or the
// window isn't on the herdr side.
func TestSettingsAppLocal(t *testing.T) {
	a := New()
	if a.settingsApp() != a {
		t.Error("no herdr side: not this computer's Settings")
	}
	a.hds.reg = herdr.NewRegistry("http://127.0.0.1:1", hdmRemote(), hdsPrefs{})
	a.navigate("/agents")
	if a.settingsApp() != a {
		t.Error("herdr side on this computer: not this computer's Settings")
	}
}
