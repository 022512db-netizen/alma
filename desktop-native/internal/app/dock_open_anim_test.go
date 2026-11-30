package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The dock open report (Windows, 0.4.501, 2560×1440): opening the dock
// dropped frames while every other animation was smooth. Each frame of the
// 300 ms width transition laid the dock's contents out again at that
// frame's width. The contents are now laid out at the width the dock
// settles at and clipped by the animating box, as the TSX's
// overflow-hidden does.

// The Outputs tab's empty state: text only the dock shows.
const dockAnimText = "No files yet"

func dockAnimApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, _ := liveApp()
	a.sidebarShown = true
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1" // bound: the tab's contents, not "Preparing…"
	s.tab = artTabOutputs
	tt := ui.NewTester(a.View, 1280, 900)
	for i := 0; i < 5; i++ {
		tt.Frame()
		tt.Advance(500e6)
	}
	tt.Frame()
	return a, tt
}

func TestDockContentDoesNotReflowWhileOpening(t *testing.T) {
	a, tt := dockAnimApp(t)
	s := a.artS()
	if _, ok := tt.Find(dockAnimText); ok {
		t.Fatal("output shown with the dock closed")
	}
	a.artOpen(artTabOutputs)
	tt.Frame()
	var xs []float32
	effW := a.artEffectiveWidth(1280)
	for i := 0; i < 30; i++ {
		tt.Advance(time.Second / 60)
		if s.renderedW != effW {
			t.Errorf("frame %d: contents laid out %v wide, want the settled %v", i, s.renderedW, effW)
		}
		if r, ok := tt.Find(dockAnimText); ok && r.H > 0 {
			xs = append(xs, r.X)
		}
	}
	tt.Advance(time.Second)
	tt.Frame()
	in, ok := tt.Find(dockAnimText)
	if !ok {
		t.Fatalf("settled dock shows no output; texts %q", tt.Texts())
	}
	if len(xs) < 5 {
		t.Fatalf("only %d animation frames showed the contents", len(xs))
	}
	moved := false
	for _, x := range xs {
		if x != xs[0] {
			moved = true
		}
	}
	if !moved {
		t.Error("the contents never moved: the dock did not animate open")
	}
	if last := xs[len(xs)-1]; last < in.X {
		t.Errorf("contents at %v while opening, past their settled %v", last, in.X)
	}
}

func TestDockContentDoesNotReflowWhileClosing(t *testing.T) {
	a, tt := dockAnimApp(t)
	s := a.artS()
	a.artOpen(artTabOutputs)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find(dockAnimText); !ok {
		t.Fatalf("open dock shows no output; texts %q", tt.Texts())
	}
	effW := a.artEffectiveWidth(1280)
	a.artSetOpen(false)
	tt.Frame()
	seen := 0
	for i := 0; i < 30; i++ {
		tt.Advance(time.Second / 60)
		r, ok := tt.Find(dockAnimText)
		if !ok || r.W < 1 {
			continue // clipped away
		}
		seen++
		if s.renderedW != effW {
			t.Errorf("closing frame %d: contents laid out %v wide, want the settled %v", i, s.renderedW, effW)
		}
	}
	if seen < 3 { // centred, it is clipped away early
		t.Fatalf("contents shown in only %d closing frames", seen)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find(dockAnimText); ok {
		t.Error("output still shown after the dock closed")
	}
}

// A dock whose saved tab no longer exists (Tools, removed) opens on its
// default tab rather than on an empty body.
func TestArtSavedTabDropsRemovedTab(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	artSaveTab("ws-old", "tools")
	if got := artSavedTab("ws-old"); got != "" {
		t.Errorf("saved removed tab read back as %q, want none", got)
	}
	artSaveTab("ws-new", artTabDiff)
	if got := artSavedTab("ws-new"); got != artTabDiff {
		t.Errorf("saved tab %q, want %q", got, artTabDiff)
	}
}
