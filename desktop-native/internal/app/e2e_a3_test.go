//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EA3Parity drives the a3 feature-parity fixes against a live server:
// the browser's environment dialog and tab defaults, an agent tab revealing
// the Browser, the @object page's surface actions, `alma ref open`, and the
// Changes tab's own 5s refresh.
func TestE2EA3Parity(t *testing.T) {
	e := artE2ESetup(t, false)
	a := e.a
	e.wait(t, "dock ready", a.artReady)
	s := a.artS()
	b := a.bpS()
	w := a.bpWorkspace(s.wsID)
	a.artSetTab(artTabPreview)
	a.artSetOpen(true)
	e.idle(800 * time.Millisecond)

	// "New environment" from the Environments section only creates it.
	n := len(w.tabs)
	a.bpOpenEnvDialog(nil)
	b.envDlg.name = "Work"
	a.bpEnvSubmit()
	if len(w.tabs) != n {
		t.Fatalf("the section's New environment opened a tab (%d → %d)", n, len(w.tabs))
	}
	if len(a.bpEnvs()) != 1 {
		t.Fatalf("environments: %+v", a.bpEnvs())
	}
	// From a tab's menu it moves that tab into the new environment.
	tab := a.bpOpenURL(w, "https://example.com/", "user")
	b.menu = &bpMenu{tabID: tab.id, x: 900, y: 120, sub: true}
	e.idle(400 * time.Millisecond)
	a.bpOpenEnvDialog(nil)
	moved := ""
	b.envDlg.then = func(id string) { a.bpOpenInEnv(w, tab, id); moved = id }
	b.envDlg.name = "Personal"
	a.bpEnvSubmit()
	if moved == "" || w.activeTab() == nil || w.activeTab().envID != moved {
		t.Fatalf("the tab did not move into the new environment (moved=%q)", moved)
	}
	b.menu = nil

	// Closing the last tab leaves a blank one in the default environment.
	for len(w.tabs) > 0 {
		last := w.tabs[0]
		last.pinned = false
		a.bpClose(w, last.id)
		if len(w.tabs) == 1 && w.tabs[0].url == "" {
			break
		}
	}
	if len(w.tabs) != 1 || w.tabs[0].envID != "" {
		t.Fatalf("replacement tab: %+v", w.tabs)
	}
	e.idle(400 * time.Millisecond)

	// An agent tab switches a dock open on another tab to the Browser.
	a.artSetTab(artTabFiles)
	a.bpA3AgentReveal(s.wsID)
	if s.tab != artTabPreview {
		t.Fatalf("dock tab = %q, want the Browser", s.tab)
	}
	// ...but a closed dock stays closed.
	a.artSetOpen(false)
	a.artSetTab(artTabFiles)
	a.bpA3AgentReveal(s.wsID)
	if s.open || s.tab != artTabFiles {
		t.Fatal("a closed dock must stay closed")
	}
	e.idle(600 * time.Millisecond)

	// The @object page's route action navigates.
	artMentionSurfaceHook(a, api.ArtRefSurfaceAction{Surface: "route", Params: map[string]any{"route": "/team"}})
	e.idle(600 * time.Millisecond)
	if a.cvRoute() != "/team" {
		t.Fatalf("route action: at %q", a.cvRoute())
	}
	// `alma ref open alma://thread/<id>` brings the thread back.
	data, _ := json.Marshal(map[string]any{"uri": "alma://thread/" + e.id})
	a.pjOnEvent(api.Event{Type: "reference_open", Data: data})
	e.wait(t, "reference_open opens the thread", func() bool { return a.current == e.id })

	// The Changes tab refreshes itself every 5s while shown.
	a.artSetOpen(true)
	a.artSetTab(artTabDiff)
	e.idle(800 * time.Millisecond)
	if s.diff.nextAt.IsZero() {
		t.Fatal("the Changes tab did not schedule its refresh")
	}
	s.diff.nextAt = time.Now().Add(-time.Millisecond) // due
	e.tt.Frame()
	if !s.diff.busy && s.diff.nextAt.Before(time.Now()) {
		t.Fatal("a due refresh did not fetch")
	}
	e.wait(t, "diff refresh lands", func() bool { return !s.diff.busy })
}
