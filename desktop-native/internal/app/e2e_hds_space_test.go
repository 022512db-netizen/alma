//go:build e2e

package app

// Origin 8167b572 (HerdrSidebar.test.tsx): with the space chips scrolled
// out of sight, the header names the space in view and switches it from a
// menu.

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdsSpaceSwitcher(t *testing.T) {
	fake := hdsFakeHerdr(t)
	// Short enough that one space's one-line rows (30 high) still scroll
	// past the chips.
	a, p, tt := hdtE2E(t, 280, 140, func(a *App, c *ui.Context, pal *theme.Palette) {
		if a.hds.reg == nil {
			return
		}
		sel := a.hdsSelected()
		ui.Column(c).Width(280).FillHeight().Children(func() {
			a.hdsHeader(c, pal, sel)
			a.hdsNav(c, pal, sel)
		})
	})
	a.post = func(fn func()) { p.post(func() { fn(); tt.Frame() }) }
	a.hdsConnect(fake)
	for end := time.Now().Add(10 * time.Second); ; {
		hdtSettle(p, tt, 100*time.Millisecond)
		if a.hds.reg != nil {
			if sel := a.hdsSelected(); sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("herdr never went live")
		}
	}
	hdtSettle(p, tt, 2*time.Second) // past the fake's second snapshot
	sel := a.hdsSelected()
	host := sel.Host.ID
	// header reports whether the header row, beside the computer, shows label.
	header := func(label string) bool {
		hr, ok := tt.Find(hdsHostName(sel.Host))
		if !ok {
			t.Fatalf("no host button: %v", tt.Texts())
		}
		for _, r := range tt.FindAll(label) {
			if r.X > hr.X+hr.W && math.Abs(float64(r.Y+r.H/2-(hr.Y+hr.H/2))) < 3 {
				return true
			}
		}
		return false
	}
	scrollTo := func(y float32) {
		tt.Scroll(140, 110, 0, y-a.hds.navScroll.Y)
		hdtSettle(p, tt, 400*time.Millisecond)
	}

	if !a.hds.barIn {
		t.Fatalf("no space chips: %q", tt.Texts())
	}
	if a.hds.navScroll.MaxY <= a.hds.barBottom {
		t.Fatalf("the list scrolls %v, not past the chips at %v", a.hds.navScroll.MaxY, a.hds.barBottom)
	}
	if header("All") {
		t.Fatal("the header names the space while the chips are in sight")
	}
	// Scrolled to where the chips' bottom edge only touches the top, they
	// still intersect.
	scrollTo(a.hds.barBottom)
	if header("All") {
		t.Fatalf("the header names the space with the chips' edge at the top (scroll %v, bar %v)", a.hds.navScroll.Y, a.hds.barBottom)
	}

	scrollTo(a.hds.barBottom + 1)
	if !header("All") {
		t.Fatalf("scrolled past the chips (%v > %v): the header does not name the space", a.hds.navScroll.Y, a.hds.barBottom)
	}
	shot(t, tt, "hds-space-header")

	if err := tt.Click("All"); err != nil { // the header's: the chip's is out of the window
		t.Fatal(err)
	}
	hdtSettle(p, tt, 400*time.Millisecond)
	if !a.hds.spaceMenu {
		t.Fatal("the space menu did not open")
	}
	shot(t, tt, "hds-space-menu")
	// The menu's rows: All, then each space, in order.
	var rows []ui.Rect
	for _, l := range []string{"All", "alma", "herdr"} {
		var row ui.Rect
		for _, r := range tt.FindAll(l) {
			if r.H > 24 && r.H < 28 && r.W > 160 && r.W < 182 { // a 26-high row of the 182-wide menu
				row = r
			}
		}
		if row.H == 0 {
			t.Fatalf("no menu row %q", l)
		}
		rows = append(rows, row)
	}
	if !(rows[0].Y < rows[1].Y && rows[1].Y < rows[2].Y) {
		t.Fatalf("menu rows out of order: %v", rows)
	}
	tt.ClickAt(rows[2].X+rows[2].W/2, rows[2].Y+rows[2].H/2)
	hdtSettle(p, tt, 400*time.Millisecond)

	var pref string
	artPrefGet("alma.herdr.project."+host, &pref)
	if got := a.hdsProject(host); got != "w2" || pref != "w2" {
		t.Fatalf("project %q, pref %q, want w2", got, pref)
	}
	if a.hds.spaceMenu || a.hds.navScroll.Y != 0 {
		t.Fatalf("after a pick: menu %v, scroll %v; want closed, at the top", a.hds.spaceMenu, a.hds.navScroll.Y)
	}
	if tt.HasText("Port the store to Go") {
		t.Fatal("the list still shows the other space")
	}
	// Back at the top, the chips name the space again; the header lets go
	// once its fade is done.
	if header("herdr") || header("All") {
		t.Fatal("the header still names the space with the chips in sight")
	}
	// Scrolled past them again, the header names the space now shown.
	if a.hds.navScroll.MaxY <= a.hds.barBottom {
		t.Fatalf("one space's list scrolls %v, not past the chips at %v", a.hds.navScroll.MaxY, a.hds.barBottom)
	}
	scrollTo(a.hds.navScroll.MaxY)
	if !header("herdr") || header("All") {
		t.Fatal("the header does not name the space picked")
	}
	shot(t, tt, "hds-space-picked")
	scrollTo(0)
	if header("herdr") {
		t.Fatal("back at the top, the header still names the space")
	}
}
