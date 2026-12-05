//go:build e2e

package app

// ⌘N on the herdr side opens the agent picker (hdnc_picker.go) instead
// of an Alma chat: ←→ change the workspace, ↓↵ or a digit start the
// agent there, Esc and ⌘N again close it, and the last pick is the next
// default.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdncPicker(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	h := &hdNewTabHost{delay: 100 * time.Millisecond}
	fake := hdNewTabFake(t, h)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		pl := a.palette(c)
		a.w3Begin(pl, nil)
		cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
			a.hdE2EPage(c, pl, "hdnc-main")
			a.hdsSidebar(c, pl, 1)
			a.sbChrome(c, pl)
		})
		a.palShortcuts(c)
		a.hdncPicker(c, pl)
	}
	a.sbInit()
	a.hdsConnect(fake)
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p}
	e.wait(t, "herdr live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	a.hdsOpenPane(herdr.LocalHostID, "p3") // in w1, "alma"
	e.wait(t, "p3's chat", func() bool { return tt.HasText("Chat of p3.") })
	e.idle(400 * time.Millisecond)

	v, _ := a.palBinding("newChatThread")
	mods, key, ok := kbSParse(v)
	if !ok {
		t.Fatalf("binding %q", v)
	}
	cmdN := func() {
		tt.Key(mods, key)
		e.idle(300 * time.Millisecond)
	}
	route := a.cvRoute()

	// Open, close with Esc, open, close with ⌘N.
	cmdN()
	if !a.hds.nc.open || !tt.HasText("New chat") || !tt.HasText("Codex") {
		t.Fatalf("⌘N showed no picker; open=%v texts: %s", a.hds.nc.open, strings.Join(tt.Texts(), " | "))
	}
	if a.cvRoute() != route {
		t.Fatalf("⌘N left the herdr chat for %q", a.cvRoute())
	}
	if a.hds.nc.ws != "w1" || a.hds.nc.sel != 0 {
		t.Errorf("opened on ws %q row %d, want w1 row 0 (Claude Code)", a.hds.nc.ws, a.hds.nc.sel)
	}
	shot(t, tt, "hdnc-open")
	tt.Key(0, ui.KeyEscape)
	e.idle(300 * time.Millisecond)
	if a.hds.nc.open || tt.HasText("New chat") {
		t.Fatalf("Esc left the picker up")
	}
	cmdN()
	cmdN()
	if a.hds.nc.open {
		t.Fatalf("⌘N again left the picker up")
	}

	// ←→ go round the workspaces; ↓↵ starts Codex.
	cmdN()
	tt.Key(0, ui.KeyRight)
	e.idle(50 * time.Millisecond)
	if a.hds.nc.ws != "w2" || !tt.HasText("herdr") {
		t.Errorf("→ went to %q, want w2", a.hds.nc.ws)
	}
	shot(t, tt, "hdnc-ws2")
	tt.Key(0, ui.KeyRight)
	e.idle(50 * time.Millisecond)
	if a.hds.nc.ws != "w1" {
		t.Errorf("→ again went to %q, want w1 (wrapped)", a.hds.nc.ws)
	}
	tt.Key(0, ui.KeyDown)
	e.idle(50 * time.Millisecond)
	shot(t, tt, "hdnc-codex")
	tt.Key(0, ui.KeyEnter)
	e.wait(t, "codex started in p9", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i, m := range h.method {
			if m == "agent.start" && h.params[i]["kind"] == "codex" && h.params[i]["pane_id"] == "p9" {
				return true
			}
		}
		return false
	})
	h.mu.Lock()
	for i, m := range h.method {
		if m == "tab.create" && h.params[i]["workspace_id"] != "w1" {
			t.Errorf("tab.create in %v, want w1", h.params[i]["workspace_id"])
		}
	}
	h.mu.Unlock()
	e.wait(t, "p9 open", func() bool { return a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p9") })
	if a.hds.nc.open {
		t.Errorf("the picker stayed up after starting")
	}

	// The last pick is the next default; a digit starts its row.
	e.idle(300 * time.Millisecond)
	cmdN()
	if a.hds.nc.sel != 1 {
		t.Errorf("reopened on row %d, want 1 (Codex, the last pick)", a.hds.nc.sel)
	}
	if !a.hds.nc.open {
		t.Fatalf("no picker the second time")
	}
	h.mu.Lock()
	n := len(h.method)
	h.mu.Unlock()
	tt.Key(0, ui.Key3) // pi
	e.wait(t, "pi started", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i := n; i < len(h.method); i++ {
			if h.method[i] == "agent.start" && h.params[i]["kind"] == "pi" {
				return true
			}
		}
		return false
	})
}
