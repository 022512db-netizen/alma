//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The dock's fill and restore in the whole window, sidebar and all,
// against a sandboxed server: the report's sidebar dragged wider (340),
// the dock dragged to 420; filled, Restore and Close are inside the
// window; Restore, Esc and ⌥⌘F each give the 420 back; and a second App
// on the same prefs and server (a restart) opens the dock filled, Restore
// giving 420 again.
func TestE2EDockFillRoundTrip(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	c1E2EOpenDock(t, e)
	s := a.artS()
	a.sb.width = 340
	a.artSaveWidth(420)
	tt.Move(300, 500)
	e.idle(800 * time.Millisecond)
	const W = 1280
	inside := func(what string, filled bool) ui.Rect {
		t.Helper()
		l := a.artFillLabel(filled)
		r, ok := tt.Find(l)
		if !ok {
			t.Fatalf("%s: %q not rendered", what, l)
		}
		if r.X < 0 || r.X+r.W > W {
			t.Fatalf("%s: %q at %+v, outside the %d window", what, l, r, W)
		}
		return r
	}
	if s.renderedW != 420 {
		t.Fatalf("dock %v before the fill, want 420", s.renderedW)
	}
	r := inside("before", false)
	t.Logf("before: sidebar %v, dock %v, fill button %+v", a.sb.width, s.renderedW, r)
	shot(t, tt, "dockfill-1-before")

	fillKey := func() {
		v, _ := a.palBinding("toggleDockFill")
		mods, key, ok := kbSParse(v)
		if !ok {
			t.Fatalf("binding %q", v)
		}
		tt.Key(mods, key)
	}
	for i, how := range []string{"button", "esc", "shortcut"} {
		if how == "shortcut" {
			fillKey()
		} else if err := tt.Click(a.artFillLabel(false)); err != nil {
			t.Fatal(err)
		}
		e.idle(800 * time.Millisecond)
		if !a.bpFocusActive() {
			t.Fatalf("%s round: not filled", how)
		}
		want := float32(W) - a.artSidebarOccupied() - a.artPanelW()
		if s.renderedW != want {
			t.Errorf("%s round: filled dock %v, want %v", how, s.renderedW, want)
		}
		r := inside(how+" filled", true)
		if cl, ok := tt.Find("Close"); !ok || cl.X+cl.W > W {
			t.Errorf("%s round: Close at %+v", how, cl)
		}
		if i == 0 {
			t.Logf("filled: dock %v (window %d - sidebar %v), restore button %+v", s.renderedW, W, a.artSidebarOccupied(), r)
			shot(t, tt, "dockfill-2-filled")
		}
		switch how {
		case "button":
			if err := tt.Click(a.artFillLabel(true)); err != nil {
				t.Fatal(err)
			}
		case "esc":
			tt.Key(0, ui.KeyEscape)
		case "shortcut":
			fillKey()
		}
		e.idle(800 * time.Millisecond)
		if a.bpFocusActive() || s.renderedW != 420 {
			t.Fatalf("restored by %s: filled %v, dock %v, want 420", how, a.bpFocusActive(), s.renderedW)
		}
		t.Logf("restored by %s: dock %v", how, s.renderedW)
		if i == 0 {
			shot(t, tt, "dockfill-3-restored")
		}
	}

	// Filled, then a restart.
	if err := tt.Click(a.artFillLabel(false)); err != nil {
		t.Fatal(err)
	}
	e.idle(800 * time.Millisecond)
	p := &pump{ch: make(chan func(), 4096)}
	a2 := New()
	a2.post = p.post
	tt2 := ui.NewTester(a2.View, W, 820)
	tt2.SetScale(2)
	a2.Connect(e.base)
	t.Cleanup(a2.Close)
	e2 := &artE2E{a: a2, tt: tt2, p: p, ws: e.ws, id: e.id, base: e.base}
	p.until(t, "connect", 20*time.Second, tt2, func() bool { return a2.connected && a2.threadsReady && a2.settingsTree != nil })
	a2.openThread(e.id)
	e2.settle(t, "thread open", func() bool { return a2.current == e.id && a2.states[e.id] != nil && a2.states[e.id].data != nil })
	a2.sbInit()
	a2.sb.width = 340
	if !a2.artS().open {
		a2.artSetOpen(true)
	}
	tt2.Move(300, 500)
	e2.idle(1200 * time.Millisecond)
	s2 := a2.artS()
	if !a2.bpFocusActive() {
		t.Fatal("the restart forgot the fill")
	}
	r2 := func() ui.Rect {
		r, ok := tt2.Find(a2.artFillLabel(true))
		if !ok || r.X+r.W > W {
			t.Fatalf("after the restart, Restore at %+v (found %v)", r, ok)
		}
		return r
	}()
	t.Logf("after restart: filled, dock %v, restore button %+v", s2.renderedW, r2)
	shot(t, tt2, "dockfill-4-restarted-filled")
	if err := tt2.Click(a2.artFillLabel(true)); err != nil {
		t.Fatal(err)
	}
	e2.idle(800 * time.Millisecond)
	if a2.bpFocusActive() || s2.renderedW != 420 {
		t.Fatalf("restored after the restart: filled %v, dock %v, want 420", a2.bpFocusActive(), s2.renderedW)
	}
	t.Logf("after restart, restored: dock %v", s2.renderedW)
	shot(t, tt2, "dockfill-5-restarted-restored")
}
