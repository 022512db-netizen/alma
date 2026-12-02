//go:build e2e

package app

// An asleep herdr chat (Alma quit its idle agent and kept the tab) shows a
// small green leaf before its time in the sidebar; woken, the leaf goes.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdsSleepLeaf(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) { hdsLeafE2E(t, dark) })
	}
}

func hdsLeafE2E(t *testing.T, dark bool) {
	// "Refactor the hosts list" (p3) sleeps in the first snapshot and is
	// woken in the second.
	hdsFixtureAsleep = func(p4, pane string) bool { return pane == "p3" && p4 == "working" }
	t.Cleanup(func() { hdsFixtureAsleep = nil })
	fake := hdsFakeHerdr(t)
	a, p, tt := hdtE2E(t, 280, 560, func(a *App, c *ui.Context, pal *theme.Palette) {
		if a.hds.reg == nil {
			return
		}
		sel := a.hdsSelected()
		ui.Column(c).Width(280).FillHeight().Background(pal.Sidebar).Children(func() {
			a.hdsHeader(c, pal, sel)
			a.hdsNav(c, pal, sel)
		})
	})
	tt.SetDark(dark)
	a.post = func(fn func()) { p.post(func() { fn(); tt.Frame() }) }
	a.hdsConnect(fake)
	name := func(s string) string { return "hds-leaf-" + artScheme(dark) + "-" + s }
	pane := func(id string) *herdr.Pane {
		if a.hds.reg == nil {
			return nil
		}
		sel := a.hdsSelected()
		if !sel.State.Live {
			return nil
		}
		return sel.State.Snapshot.FindPane(id)
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
			hdtSettle(p, tt, 30*time.Millisecond)
		}
	}
	wait("p3 asleep", func() bool { pn := pane("p3"); return pn != nil && pn.Sleeping })
	hdtSettle(p, tt, 500*time.Millisecond)
	asleep, awake := hdsLeafGreen(tt, "Refactor the hosts list"), hdsLeafGreen(tt, "Look into flaky tests")
	shot(t, tt, name("a-asleep"))
	t.Logf("green pixels in the rows: asleep %d, awake %d", asleep, awake)
	if asleep < 12 || awake > 2 {
		t.Fatalf("leaf green: asleep row %d, awake row %d", asleep, awake)
	}

	wait("p3 woken", func() bool { pn := pane("p3"); return pn != nil && !pn.Sleeping })
	hdtSettle(p, tt, 600*time.Millisecond)
	shot(t, tt, name("b-woken"))
	if g := hdsLeafGreen(tt, "Refactor the hosts list"); g > 2 {
		t.Fatalf("the woken chat still shows %d green pixels", g)
	}
}

// hdsLeafGreen counts the green pixels of a row (Find gives the row's
// button), past its agent mark (the tester draws at scale 2).
func hdsLeafGreen(tt *ui.Tester, title string) int {
	r, ok := tt.Find(title)
	if !ok {
		return -1
	}
	img := tt.Image()
	n := 0
	for y := int((r.Y - 4) * 2); y < int((r.Y+r.H+4)*2); y++ {
		for x := int((r.X + 24) * 2); x < int((r.X+r.W)*2); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			R, G, B := int(cr>>8), int(cg>>8), int(cb>>8)
			if G > R+18 && G > B+6 {
				n++
			}
		}
	}
	return n
}
