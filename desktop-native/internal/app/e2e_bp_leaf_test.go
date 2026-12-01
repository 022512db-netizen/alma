//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EBpSleepLeaf: a tab whose page went to sleep (bpSleep) shows a
// green leaf where its globe was, crossing over (leaf-mid: part way in);
// the tabs awake and the one on screen keep their globe; showing the tab
// again wakes it and the leaf goes. Light and dark.
func TestE2EBpSleepLeaf(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(s string) string { return "bp-leaf-" + artScheme(dark) + "-" + s }
			e.wait(t, "dock ready", a.artReady)
			a.artSetTab(artTabPreview)
			a.artSetOpen(true)
			e.idle(1000 * time.Millisecond)

			w := a.bpWorkspace(a.artS().wsID)
			t1 := a.bpOpenURL(w, "https://example.com/", "user")
			t1.title = "Example Domain"
			e.idle(500 * time.Millisecond)
			t2 := a.bpOpenURL(w, "https://github.com/yetone/alma", "user")
			t2.title = "GitHub - alma"
			e.idle(500 * time.Millisecond)
			t3 := a.bpOpenURL(w, "about:blank", "user")
			t3.title = "Docs"
			w.active = t3.id
			e.idle(800 * time.Millisecond)
			if bpAsleep(w, t2) || bpAsleep(w, t3) {
				t.Fatal("a tab with its page (or on screen) counts as asleep")
			}
			awake := leafGreen(tt, "GitHub - alma")
			shot(t, tt, name("a-awake"))

			a.bpSleep(t1) // bp_sleep.go lets its page go
			if !bpAsleep(w, t1) {
				t.Fatal("a tab whose page went is not asleep")
			}
			tt.Frame()
			tt.Advance(70 * time.Millisecond)
			tt.Frame()
			mid := leafGreen(tt, "Example Domain")
			shot(t, tt, name("b-leaf-mid"))
			e.idle(600 * time.Millisecond)
			full := leafGreen(tt, "Example Domain")
			shot(t, tt, name("c-leaf"))
			t.Logf("green pixels by the tab's title: awake tab %d, falling asleep %d, asleep %d", awake, mid, full)
			if full < 12 || awake > 2 {
				t.Fatalf("leaf green: asleep %d, awake %d", full, awake)
			}
			if !(mid > 0 && mid < full) {
				t.Fatalf("the leaf did not cross in: %d part way, %d at rest", mid, full)
			}

			// Hovered, the tab says so.
			r, ok := tt.Find("Example Domain")
			if !ok {
				t.Fatal("no Example Domain tab")
			}
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("d-tip"))
			tt.Move(5, 5)

			// Shown again, it wakes: the page loads (the tester has no
			// WebKit: as bpEnsureView starts it) and the leaf goes.
			w.active = t1.id
			t1.slept = false
			e.idle(800 * time.Millisecond)
			if bpAsleep(w, t1) {
				t.Fatal("the tab on screen is still asleep")
			}
			if g := leafGreen(tt, "Example Domain"); g > 2 {
				t.Fatalf("the woken tab still shows %d green pixels", g)
			}
			shot(t, tt, name("e-woken"))
		})
	}
}

// leafGreen counts the green pixels of the icon of the tab titled title:
// the first 18pt of the row Find gives, icon and title (the tester draws at
// scale 2).
func leafGreen(tt *ui.Tester, title string) int {
	r, ok := tt.Find(title)
	if !ok {
		return -1
	}
	img := tt.Image()
	n := 0
	for y := int((r.Y - 2) * 2); y < int((r.Y+r.H+2)*2); y++ {
		for x := int(r.X * 2); x < int((r.X+18)*2); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			R, G, B := int(cr>>8), int(cg>>8), int(cb>>8)
			if G > R+18 && G > B+6 {
				n++
			}
		}
	}
	return n
}
