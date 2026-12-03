//go:build e2e

package app

// The herdr sidebar's titles take the same torch as Alma's (sidebar_lamp.go):
// the word under the pointer lights around it, and the light fades out
// once the pointer leaves.

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestE2EHdsLamp(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) { hdsLampE2E(t, dark) })
	}
}

func hdsLampE2E(t *testing.T, dark bool) {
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
	lamp := func(id string) *sbLampSt {
		sbLampsMu.Lock()
		defer sbLampsMu.Unlock()
		return sbLamps[a][id]
	}
	const title, id = "Refactor the hosts list", "hds:t3"
	var r ui.Rect
	for end := time.Now().Add(10 * time.Second); ; {
		var ok bool
		if r, ok = tt.Find(title); ok {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no row %q", title)
		}
		hdtSettle(p, tt, 30*time.Millisecond)
	}
	// The fake's second snapshot (p4 done, 1.5s in) reorders the list:
	// point at the row once it has settled where it stays.
	for end := time.Now().Add(10 * time.Second); ; {
		sel := a.hdsSelected()
		if pn := sel.State.Snapshot.FindPane("p4"); sel.State.Live && pn != nil && pn.AgentStatus == herdr.StatusDone {
			break
		}
		if time.Now().After(end) {
			t.Fatal("never: p4 done")
		}
		hdtSettle(p, tt, 30*time.Millisecond)
	}
	hdtSettle(p, tt, 800*time.Millisecond)
	if r, _ = tt.Find(title); r.W < 100 {
		t.Fatalf("row %q not laid out: %+v", title, r)
	}
	name := func(s string) string { return "hds-lamp-" + artScheme(dark) + "-" + s }

	// The settles run frames by the wall clock, so a busy host needs
	// longer: each step waits for its state, up to a bound.
	until := func(what string, ok func(st *sbLampSt) bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(lamp(id)); {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, lamp(id))
			}
			hdtSettle(p, tt, 50*time.Millisecond)
		}
	}
	tt.Move(r.X+r.W*.4, r.Y+r.H/2)
	until(title+" lit under the pointer", func(st *sbLampSt) bool { return st != nil && st.si > .99 })
	shot(t, tt, name("a-lit"))
	// Along the word (r is the whole row), the light follows.
	to := r.X + r.W*.7
	tt.Move(to, r.Y+r.H/2)
	until("the light follows the pointer to x="+strconv.Itoa(int(to)), func(st *sbLampSt) bool { return st != nil && abs32f(st.x-to) < 1 })
	shot(t, tt, name("b-follow"))

	// navlamp fades a tenth of the way a frame: gone in ~45 frames.
	tt.Move(270, 550)
	until("the light goes once the pointer left", func(st *sbLampSt) bool { return st == nil })
}
