//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A muted chat's bell follows its title rather than standing in a column
// lined up across the list: that column, as wide as the widest time, left
// a Working row (a spinner, no time) a time's width of nothing between
// its bell and its spinner.
func TestE2EHdsMuteInline(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) { hdsMuteInlineE2E(t, dark, scheme, 280) })
	}
	// Narrow, the title gives way to its bell, not the other way round.
	t.Run("narrow", func(t *testing.T) { hdsMuteInlineE2E(t, true, "narrow", 170) })
}

func hdsMuteInlineE2E(t *testing.T, dark bool, scheme string, w int) {
	hdsFakeMutedTabs = []string{"t2", "t3"} // Port the store to Go (Working), Refactor the hosts list (Settled)
	t.Cleanup(func() { hdsFakeMutedTabs = nil })
	fake := hdsFakeHerdr(t)
	a, p, tt := hdtE2E(t, w, 560, func(a *App, c *ui.Context, pal *theme.Palette) {
		if a.hds.reg == nil {
			return
		}
		sel := a.hdsSelected()
		ui.Column(c).Width(float32(w)).FillHeight().Background(pal.Sidebar).Children(func() {
			a.hdsHeader(c, pal, sel)
			a.hdsNav(c, pal, sel)
		})
	})
	tt.SetDark(dark)
	a.post = func(fn func()) { p.post(func() { fn(); tt.Frame() }) }
	a.hdsConnect(fake)
	for end := time.Now().Add(10 * time.Second); ; {
		hdtSettle(p, tt, 100*time.Millisecond)
		if a.hds.reg != nil {
			sel := a.hdsSelected()
			if pn := sel.State.Snapshot.FindPane("p4"); sel.State.Live && pn != nil && pn.AgentStatus == herdr.StatusDone && sel.State.MutedTabs["t2"] {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatal("herdr never reached the second snapshot with its mutes")
		}
	}
	hdtSettle(p, tt, 1200*time.Millisecond)
	tt.Move(270, 550)
	hdtSettle(p, tt, 300*time.Millisecond)

	// The title's own text box: the row's button is labeled with it too,
	// and is the wider of the two.
	title := func(s string) ui.Rect {
		t.Helper()
		var best ui.Rect
		for _, r := range tt.FindAll(s) {
			if best.W == 0 || r.W < best.W {
				best = r
			}
		}
		if best.W == 0 {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		return best
	}
	bells := tt.FindAll("Muted")
	if len(bells) != 2 {
		t.Fatalf("%d muted bells, want 2", len(bells))
	}
	for _, s := range []string{"Port the store to Go", "Refactor the hosts list"} {
		r := title(s)
		var bell *ui.Rect
		for i, b := range bells {
			if b.Y+b.H > r.Y && b.Y < r.Y+r.H {
				bell = &bells[i]
			}
		}
		if bell == nil {
			t.Fatalf("no bell on %q's line (title %+v, bells %+v)", s, r, bells)
		}
		if bell.X+bell.W > float32(w)-8 {
			t.Fatalf("%q's bell pushed out of the row: %+v in %v", s, *bell, w)
		}
		if gap := bell.X - (r.X + r.W); gap < 0 || gap > 8 {
			t.Fatalf("%q's bell %v pt after its title, want it right behind it (title %+v, bell %+v)", s, gap, r, *bell)
		}
		if mid, bmid := r.Y+r.H/2, bell.Y+bell.H/2; mid-bmid > 1.5 || bmid-mid > 1.5 {
			t.Fatalf("%q's bell off its title's line: %v vs %v", s, bmid, mid)
		}
	}
	if sp, ok := tt.Find("Working…"); !ok {
		t.Fatalf("no spinner in %q", tt.Texts())
	} else if wb := bells[0]; wb.X+wb.W > sp.X {
		t.Fatalf("the Working row's bell %+v runs into its spinner %+v", wb, sp)
	}
	shot(t, tt, "hds-mute-inline-"+scheme)
}
