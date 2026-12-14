//go:build e2e

package app

// The dock's Subagents tab beside a herdr chat: there once the chat has
// started a subagent, each a line with its state, task and kind; a click
// opens its log, the hover glyph its outputs in the Outputs tab.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func artHasTab(s *artState, id string) bool {
	for _, t := range s.tabs() {
		if t.id == id {
			return true
		}
	}
	return false
}

// dockFind is s as the dock draws it: the rightmost of its matches (the
// chat's own subagent cards are to the left).
func dockFind(t *testing.T, e *hdcE2E, s string) ui.Rect {
	t.Helper()
	all := e.tt.FindAll(s)
	if len(all) == 0 {
		t.Fatalf("%q not found; texts: %s", s, strings.Join(e.tt.Texts(), " | "))
	}
	r := all[0]
	for _, o := range all[1:] {
		if o.X > r.X {
			r = o
		}
	}
	return r
}

func TestE2EDockAgents(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			hdcE2EFixture, hdcE2EDock = outPanelFixture, true
			t.Cleanup(func() { hdcE2EFixture, hdcE2EDock = nil, false })
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "the dock", func() bool { return e.a.artS().hd && e.a.artOwner() == "hd:local:p2" })
			e.until(t, "the transcript", func() bool { return tt.HasText("Wrote the notes and a one-page report.") })
			s := e.a.artS()
			e.until(t, "the Subagents tab", func() bool { return artHasTab(s, artTabAgents) })
			e.a.artSetTab(artTabAgents)
			e.a.artSetOpen(true)
			tt.Frame()
			e.idle(800 * time.Millisecond)
			e.until(t, "the list", func() bool { return tt.HasText("Collect launch metrics") })
			for _, w := range []string{"Subagents", "Survey competitor pricing", "general-purpose", "Explore"} {
				if !tt.HasText(w) {
					t.Errorf("no %q in the tab: %s", w, strings.Join(tt.Texts(), " | "))
				}
			}
			// Newest first.
			if a, b := dockFind(t, e, "Collect launch metrics"), dockFind(t, e, "Survey competitor pricing"); a.Y >= b.Y {
				t.Errorf("the newest subagent is not first: %v %v", a, b)
			}
			e.idle(600 * time.Millisecond)
			shot(t, tt, "dock-agents-"+scheme)

			// Hovering a row shows its outputs glyph.
			r := dockFind(t, e, "Survey competitor pricing")
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			shot(t, tt, "dock-agents-hover-"+scheme)

			// A click opens the subagent's log.
			closes := map[ui.Rect]bool{}
			for _, c := range tt.FindAll("Close") {
				closes[c] = true
			}
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			hs := e.a.hdcSt()
			ps := hs.pane(e.a.hdcSelection())
			if !ps.subDlg.open || ps.subDlg.tool == nil || ps.subDlg.tool.ID != "g1" {
				t.Fatalf("the click did not open g1's log: %+v", ps.subDlg)
			}
			shot(t, tt, "dock-agents-log-"+scheme)
			// Its header has a close button that closes it (Discord: earthchen).
			var x []ui.Rect
			for _, c := range tt.FindAll("Close") {
				if !closes[c] {
					x = append(x, c)
				}
			}
			if len(x) != 1 {
				t.Fatalf("want one new close button in the log, got %v", x)
			}
			tt.ClickAt(x[0].X+x[0].W/2, x[0].Y+x[0].H/2)
			e.idle(500 * time.Millisecond)
			if ps.subDlg.open {
				t.Fatalf("the close button left the log open")
			}

			// Its outputs glyph moves to Outputs, on that subagent.
			e.a.artAgentsShowOutputs(s, "g2")
			e.idle(300 * time.Millisecond)
			if s.tab != artTabOutputs || s.outputs.task != "g2" {
				t.Errorf("tab %q task %q; want Outputs on g2", s.tab, s.outputs.task)
			}
		})
	}
}

// A chat without a subagent has no Subagents tab.
func TestE2EDockAgentsNone(t *testing.T) {
	hdcE2EFixture, hdcE2EDock = func(fx *hdcFixture) { outPanelFixtureN(fx, 0) }, true
	t.Cleanup(func() { hdcE2EFixture, hdcE2EDock = nil, false })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "the transcript", func() bool { return tt.HasText("Wrote the notes and a one-page report.") })
	e.idle(300 * time.Millisecond)
	if artHasTab(e.a.artS(), artTabAgents) {
		t.Errorf("a Subagents tab for a chat that started none")
	}
}
