package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

// TestQwNtDismissRoute: entering a thread puts away its kept card and any
// queued one for it, and leaves the others (Discord: jym).
func TestQwNtDismissRoute(t *testing.T) {
	chime, speak, use, maxVis := qwNtChime, qwNtSpeak, hdnUseSystem, qwNtMaxVisible
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false }
	qwNtMaxVisible = 1
	qwNt = qwNtManager{}
	t.Cleanup(func() {
		qwNtChime, qwNtSpeak, hdnUseSystem, qwNtMaxVisible = chime, speak, use, maxVis
		qwNt = qwNtManager{}
	})
	a := &App{settingsTree: map[string]any{"general": map[string]any{"notificationsStay": true}}}
	var gone []string
	note := func(title, route string) {
		a.qwNtNotify(qwNtNotification{Title: title, Route: route, OnDismiss: func() { gone = append(gone, title) }})
	}
	note("a", "t1")
	if top := qwNtTop(); top == nil || top.n.Title != "a" || !top.kept {
		t.Fatalf("first card not kept on screen: %+v", top)
	}
	qwNt.queue = append(qwNt.queue,
		&qwNtItem{id: "b", n: qwNtNotification{Title: "b", Route: "t2", OnDismiss: func() { gone = append(gone, "b") }}},
		&qwNtItem{id: "c", n: qwNtNotification{Title: "c", Route: "t1", OnDismiss: func() { gone = append(gone, "c") }}})

	a.qwNtDismissRoute("t1")
	if len(qwNt.visible) != 0 || len(qwNt.leaving) != 1 || qwNt.leaving[0].n.Title != "a" {
		t.Fatalf("t1's card still on screen: visible %d leaving %d", len(qwNt.visible), len(qwNt.leaving))
	}
	if len(qwNt.queue) != 1 || qwNt.queue[0].n.Title != "b" {
		t.Fatalf("queue = %d, want only b", len(qwNt.queue))
	}
	if !slices.Equal(gone, []string{"c"}) {
		t.Fatalf("onDismiss = %v, want [c] (a's runs as its swipe ends)", gone)
	}
	a.qwNtDismissRoute("elsewhere")
	if len(qwNt.queue) != 1 {
		t.Fatal("another route dropped b")
	}
}

// TestHdnRoutedClose: a system notification (Linux) for a thread is
// removed once the thread is entered.
func TestHdnRoutedClose(t *testing.T) {
	use, show, closeFn := hdnUseSystem, hdnShow, hdnClose
	t.Cleanup(func() {
		hdnUseSystem, hdnShow, hdnClose = use, show, closeFn
		clear(hdnRouted)
	})
	hdnUseSystem = func() bool { return true }
	hdnShow = func(mygo.NotificationOptions, func(), func(string)) error { return nil }
	var closed []string
	hdnClose = func(id string) { closed = append(closed, id) }
	a := &App{}
	a.hdnSystem(qwNtNotification{Title: "x", Route: "t9"}, hdnSpec{})
	a.hdnSystem(qwNtNotification{Title: "y", Route: "/agents/h/p"}, hdnSpec{ID: "herdr:h:p"})
	a.qwNtDismissRoute("t9")
	a.qwNtDismissRoute("/agents/h/p")
	a.qwNtDismissRoute("t9")
	if !slices.Equal(closed, []string{"route:t9", "herdr:h:p"}) {
		t.Fatalf("closed %v", closed)
	}
}

// TestQwNtDismissRouteOtherWindow: a window opened with New Window that
// shows the thread puts away the first window's card for it (Discord:
// jym); a Quick Chat-like App of its own does not.
func TestQwNtDismissRouteOtherWindow(t *testing.T) {
	chime, speak, use := qwNtChime, qwNtSpeak, hdnUseSystem
	qwNtChime, qwNtSpeak = func() {}, func(*App, string) {}
	hdnUseSystem = func() bool { return false }
	qwNt = qwNtManager{}
	t.Cleanup(func() {
		qwNtChime, qwNtSpeak, hdnUseSystem = chime, speak, use
		qwNt = qwNtManager{}
	})
	main := &App{settingsTree: map[string]any{"general": map[string]any{"notificationsStay": true}}}
	main.qwNtNotify(qwNtNotification{Title: "a", Route: "t1"})
	if len(qwNt.visible) != 1 {
		t.Fatalf("visible = %d", len(qwNt.visible))
	}
	(&App{}).qwNtDismissRoute("t1")
	if len(qwNt.visible) != 1 {
		t.Fatal("an unrelated App put the card away")
	}
	second := &App{nw: nwState{parent: main}}
	second.qwNtDismissRoute("t1")
	if len(qwNt.visible) != 0 || len(qwNt.leaving) != 1 {
		t.Fatalf("second window left the card: visible %d leaving %d", len(qwNt.visible), len(qwNt.leaving))
	}
}
