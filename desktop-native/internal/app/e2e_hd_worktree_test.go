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

	// ↵ starts Claude Code in a new tab that asks for a worktree: its page
	// opens at once and says the worktree is being made; a failure stays
	// there with what git said, and Try again makes it.
	h.mu.Lock()
	h.wtDelay, h.wtFail = 1500*time.Millisecond, "git couldn’t make the worktree: fatal: a branch named 'x' already exists"
	h.mu.Unlock()
	tt.Key(0, ui.KeyEnter)
	e.idle(250 * time.Millisecond)
	if !tt.HasText("Creating worktree…") || !tt.HasText("From the default branch") {
		t.Fatalf("no creating page; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	if a.hds.creating == nil || a.cvRoute() != herdr.PaneRoute(herdr.LocalHostID, a.hds.creating.id) {
		t.Fatalf("route %q, creating %+v", a.cvRoute(), a.hds.creating)
	}
	shot(t, tt, "hdwt-creating")
	// The computer's steps come in under the bar, a line each.
	e.wait(t, "the fetch step", func() bool { return tt.HasText("Pulling the latest from origin") })
	e.idle(150 * time.Millisecond)
	shot(t, tt, "hdwt-creating-fetch")
	e.wait(t, "the folder step", func() bool { return tt.HasText("Creating folder ~/alma/worktrees/alma/brave-otter") })
	e.idle(300 * time.Millisecond)
	if !tt.HasText("Checking repository alma") || !tt.HasText("Starting from origin/main") {
		t.Fatalf("earlier steps gone; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	shot(t, tt, "hdwt-creating-log")
	e.wait(t, "the failure", func() bool { return tt.HasText("Couldn't create the worktree") })
	e.idle(200 * time.Millisecond)
	shot(t, tt, "hdwt-failed")
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	e.idle(250 * time.Millisecond)
	if !tt.HasText("Creating worktree…") {
		t.Fatalf("no creating page on retry; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	if tt.HasText("Creating folder ~/alma/worktrees/alma/brave-otter") {
		t.Errorf("the failed try's log stayed on the retry")
	}
	e.wait(t, "the opening step", func() bool { return tt.HasText("Opening the tab") })
	e.idle(250 * time.Millisecond)
	shot(t, tt, "hdwt-creating-open")
	e.wait(t, "the new tab's page", func() bool {
		return a.hds.creating == nil && a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p9")
	})
	e.wait(t, "tab.create with a worktree", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i, m := range h.method {
			if m == "tab.create" {
				wt, _ := h.params[i]["worktree"].(map[string]any)
				id, _ := wt["progress"].(string)
				return strings.HasPrefix(id, "wt-") && h.params[i]["workspace_id"] == "w1"
			}
		}
		return false
	})
	h.mu.Lock()
	if n := len(h.puts); n != 3 {
		t.Errorf("%d puts, want 3: %v", n, h.puts)
	}
	h.mu.Unlock()

	// The Worktree… dialog: the base branch, once the hub's snapshot has
	// the tab (its screen takes the typing as it first shows).
	e.wait(t, "the snapshot with the new tab", func() bool {
		st := a.hdsSelected().Store
		return st != nil && st.State().Snapshot.FindPane("p9") != nil
	})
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

	// A failure's other way out: the tab without a worktree.
	e.idle(500 * time.Millisecond) // the dialog leaves
	h.mu.Lock()
	h.wtDelay, h.wtFail = 2*time.Second, "git couldn’t make the worktree: no free name"
	h.mu.Unlock()
	a.hdsNewTab(a.hdsSelected(), w1(), "claude")
	e.wait(t, "the base on the creating page", func() bool { return tt.HasText("From develop") })
	e.wait(t, "the second failure", func() bool { return tt.HasText("Couldn't create the worktree") })
	if err := tt.Click("Open without worktree"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "the tab without a worktree", func() bool {
		return a.hds.creating == nil && a.cvRoute() == herdr.PaneRoute(herdr.LocalHostID, "p9")
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	lastP := h.params[len(h.params)-1]
	for i := len(h.method) - 1; i >= 0; i-- {
		if h.method[i] == "tab.create" {
			lastP = h.params[i]
			break
		}
	}
	if _, ok := lastP["worktree"]; ok {
		t.Errorf("without a worktree, tab.create %v", lastP)
	}
}
