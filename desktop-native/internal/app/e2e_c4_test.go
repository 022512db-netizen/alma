//go:build e2e

package app

import (
	"errors"
	"testing"
	"time"
)

// TestE2EC4Browser: c4's browser and PiP parity on a real server thread
// with the dock bound to its workspace: per-thread tab restore, the
// background agent cap, the PiP mirror's id, label, follow and Expand, a
// full navigation closing the tab's menu, download toasts, background
// popups, and the haptics hooks.
func TestE2EC4Browser(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	e.wait(t, "dock ready", a.artReady)
	a.artSetTab(artTabPreview)
	a.artSetOpen(true)
	e.idle(800 * time.Millisecond)

	s := a.artS()
	key := bpWsKey(s.wsID)
	w := a.bpWorkspace(s.wsID)
	t1 := a.bpOpenURL(w, "https://example.com/", "user")
	t1.title = "Example"
	t2 := a.bpOpenURL(w, "https://example.org/agent", "agent")
	t2.title = "Agent page"
	w.agent = t2.id
	w.active = t1.id
	e.idle(800 * time.Millisecond)

	// 1. The dock open on the thread keeps a record of its tabs.
	rec, ok := c4ReadSessions()[e.id]
	if !ok || rec.WorkspaceID != s.wsID || len(rec.BrowserTabs) != 2 || rec.ActiveBrowserTab != 0 || rec.BrowserTabs[1].Origin != "agent" {
		t.Fatalf("session record: %v %+v", ok, rec)
	}

	// A relaunch: the workspace has no tabs, the thread is visited anew.
	delete(a.bpS().ws, key)
	a.c4S().restore.touched = nil
	e.idle(800 * time.Millisecond)
	w = a.bpS().ws[key]
	if w == nil {
		t.Fatal("workspace not recreated")
	}
	var urls []string
	for _, x := range w.tabs {
		urls = append(urls, x.url)
	}
	if len(urls) != 2 || urls[0] != "https://example.com/" || urls[1] != "https://example.org/agent" {
		t.Fatalf("restored tabs %v", urls)
	}
	if at := w.activeTab(); at == nil || at.url != "https://example.com/" {
		t.Fatalf("restored active %+v", at)
	}
	if ag := w.find(w.agent); ag == nil || ag.url != "https://example.org/agent" || ag.title != "Agent page" {
		t.Fatalf("restored agent %+v", ag)
	}
	// A workspace with pages of its own is not overwritten.
	if a.c4RestoreTabs(w, rec) {
		t.Fatal("restore over live tabs")
	}

	// 2. PiP: one mirror per workspace, labelled with the thread, on the
	// agent's tab, following it to its next tab.
	id := a.c4PipID(w, w.tabs[0])
	if id != "browser:"+key {
		t.Fatalf("pip id %q", id)
	}
	it := a.c4PipNewItem(id, w, w.tabs[0])
	if it.label != "Dock demo" || it.threadID != e.id || it.tab != w.find(w.agent) {
		t.Fatalf("pip item %+v", it)
	}
	t3 := a.bpOpenURL(w, "https://example.net/next", "agent")
	w.agent = t3.id
	a.c4PipFollow(&it)
	if it.tab != t3 || it.label != "Dock demo" {
		t.Fatalf("pip did not follow the agent: %+v", it)
	}
	// Expand with the dock closed opens the thread's dock Browser.
	a.artSetTab(artTabFiles)
	a.artSetOpen(false)
	e.idle(300 * time.Millisecond)
	a.c4PipExpand(&it)
	e.idle(500 * time.Millisecond)
	if !s.open || s.tab != artTabPreview || a.current != e.id {
		t.Fatalf("expand: open=%v tab=%q current=%q", s.open, s.tab, a.current)
	}
	e.idle(500 * time.Millisecond)

	// 3. Background agent browsers: at most 4 off-screen workspaces.
	for _, ws := range []string{"c4-w1", "c4-w2", "c4-w3", "c4-w4", "c4-w5"} {
		bw := a.bpWorkspace(ws)
		bt := a.bpOpenURL(bw, "https://example.com/"+ws, "agent")
		bw.agent = bt.id
		a.c4AgentTouch(bpWsKey(ws))
	}
	if a.c4ParkAllowed(bpWsKey("c4-w1"), a.bpS().ws[bpWsKey("c4-w1")]) {
		t.Fatal("the fifth background agent browser is still parked")
	}
	for _, ws := range []string{"c4-w2", "c4-w5"} {
		if !a.c4ParkAllowed(bpWsKey(ws), a.bpS().ws[bpWsKey(ws)]) {
			t.Fatalf("%s not parked", ws)
		}
	}
	if !a.c4ParkAllowed(key, w) {
		t.Fatal("the foreground workspace was capped")
	}

	// 4. A full navigation closes the tab's menu and drops its selection.
	z := a.bzS()
	z.menuTab, z.menu.open = t1.id, true
	z.selTab, z.selKey = t1.id, "k:1"
	a.c4PageReplaced(t1)
	if z.menu.open || z.selKey != "" {
		t.Fatalf("page replaced: menu=%v sel=%q", z.menu.open, z.selKey)
	}

	// 5. Downloads: a toast that reveals the file, or the error.
	a.c4DownloadDone("/Users/x/Downloads/report (1).pdf", nil)
	if tt := a.toasts[0]; tt.kind != toastSuccess || tt.desc != "report (1).pdf" || tt.action == "" || tt.onAction == nil {
		t.Fatalf("download toast %+v", tt)
	}
	a.c4DownloadDone("", errors.New("disk full"))
	if tt := a.toasts[0]; tt.kind != toastError || tt.desc != "disk full" {
		t.Fatalf("download error toast %+v", tt)
	}

	// 6. Cmd/Ctrl-click: a background tab after its opener.
	act, opener := w.active, w.tabs[0] // t1 went with the relaunch
	bg := a.bpOpenPopup(w, opener, "https://example.com/bg", true)
	if w.active != act || w.tabs[1] != bg {
		t.Fatalf("background popup: active %q, tabs[1] %+v", w.active, w.tabs[1])
	}

	// 7. Haptics: the settings preview and the rail's crossings.
	var played []string
	c4HapticTestHook = func(seq string) { played = append(played, seq) }
	defer func() { c4HapticTestHook = nil }()
	a.c4HapticPreview(true, "double", "medium")
	a.c4HapticPreview(false, "double", "medium")
	now := time.Unix(1000, 0)
	a.c4TimelineHaptic(1, 10, true, 5, now)
	a.c4TimelineHaptic(1, 20, true, 5, now.Add(10*time.Millisecond))
	a.c4TimelineHaptic(-1, 30, true, 5, now.Add(20*time.Millisecond)) // off the track, card up
	a.c4TimelineHaptic(2, 40, true, 5, now.Add(100*time.Millisecond))
	a.c4TimelineHaptic(-1, 50, false, 5, now.Add(200*time.Millisecond)) // card closed
	a.c4TimelineHaptic(2, 60, true, 5, now.Add(210*time.Millisecond))   // the same marker again, 110ms on
	a.c4TimelineHaptic(3, 70, true, 5, now.Add(225*time.Millisecond))   // 15ms: too fast, dropped
	a.c4TimelineHaptic(4, 80, true, 5, now.Add(400*time.Millisecond))   // the end stop
	want := []string{"medium,45,weak", "medium,25,strong", "strong", "strong", "strong,40,medium"}
	if len(played) != len(want) {
		t.Fatalf("haptics played %q, want %q", played, want)
	}
	for i := range want {
		if played[i] != want[i] {
			t.Fatalf("haptics played %q, want %q", played, want)
		}
	}
}
