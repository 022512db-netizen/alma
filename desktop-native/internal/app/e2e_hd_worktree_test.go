//go:build e2e

package app

// A workspace in a git repository offers its new chats a worktree
// (hds_worktree.go): the switch in the New Tab menu and in the ⌘N picker
// (Tab) is remembered by the computer, a new tab then asks for one, and
// the workspace's Worktree… dialog sets the branch it starts from.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdWorktree(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	h := &hdNewTabHost{delay: 100 * time.Millisecond, git: true}
	fake := hdNewTabFake(t, h)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		pl := a.palette(c)
		a.w3Begin(pl, nil)
		cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
			a.hdE2EPage(c, pl, "hdwt-main")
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
	a.hdsOpenPane(herdr.LocalHostID, "p3") // in w1
	e.wait(t, "p3's chat", func() bool { return tt.HasText("Chat of p3.") })
	e.idle(400 * time.Millisecond)
	w1 := func() herdr.Workspace { return *a.hdsSelected().State.Snapshot.FindWorkspace("w1") }
	if ws := w1(); !ws.GitRepo || ws.Worktree.On {
		t.Fatalf("w1 %+v", ws)
	}

	// The New Tab menu's switch.
	if err := tt.Click("New tab"); err != nil {
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hdwt-menu-off")
	if err := tt.Click("Worktree"); err != nil {
		t.Fatalf("no Worktree in the menu: %v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	e.wait(t, "worktree on", func() bool { return w1().Worktree.On })
	e.idle(300 * time.Millisecond)
	if !a.hds.newTabMenu {
		t.Errorf("the switch closed the menu")
	}
	shot(t, tt, "hdwt-menu-on")
	tt.Key(0, ui.KeyEscape)
	e.idle(300 * time.Millisecond)

	// ⌘N: the footer shows it on; Tab turns it off and on again.
	v, _ := a.palBinding("newChatThread")
	mods, key, ok := kbSParse(v)
	if !ok {
		t.Fatalf("binding %q", v)
	}
	a.hds.newTabMenu = false
	tt.Key(mods, key)
	e.idle(300 * time.Millisecond)
	if !a.hds.nc.open || a.hds.nc.ws != "w1" {
		t.Fatalf("no picker on w1: open=%v ws=%q", a.hds.nc.open, a.hds.nc.ws)
	}
	shot(t, tt, "hdwt-picker-on")
	tt.Key(0, ui.KeyTab)
	e.wait(t, "worktree off", func() bool { return !w1().Worktree.On })
	e.idle(200 * time.Millisecond)
	shot(t, tt, "hdwt-picker-off")
	tt.Key(0, ui.KeyTab)
	e.wait(t, "worktree on again", func() bool { return w1().Worktree.On })
	e.idle(200 * time.Millisecond)

	// ↵ starts Claude Code in a new tab that asks for a worktree.
	tt.Key(0, ui.KeyEnter)
	e.wait(t, "tab.create with a worktree", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i, m := range h.method {
			if m == "tab.create" {
				return h.params[i]["worktree"] == true && h.params[i]["workspace_id"] == "w1"
			}
		}
		return false
	})
	h.mu.Lock()
	if n := len(h.puts); n != 3 {
		t.Errorf("%d puts, want 3: %v", n, h.puts)
	}
	h.mu.Unlock()

	// The Worktree… dialog: the base branch.
	e.idle(400 * time.Millisecond)
	a.hdsOpenWorktree(w1())
	e.idle(400 * time.Millisecond)
	if !tt.HasText("Base branch") {
		t.Fatalf("no dialog; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	tt.Type("develop")
	e.idle(100 * time.Millisecond)
	shot(t, tt, "hdwt-dialog")
	tt.Key(0, ui.KeyEnter)
	e.wait(t, "base saved", func() bool { return w1().Worktree.Base == "develop" && !a.hds.worktree.open })
	h.mu.Lock()
	last := h.puts[len(h.puts)-1]
	h.mu.Unlock()
	if last["base"] != "develop" || last["on"] != true {
		t.Errorf("dialog put %v", last)
	}
}
