//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The window/OS-level alignment pass: Minesweeper's middle-click chord and
// its menu's mousedown items and blur-delayed close, the Longhorn window
// controls, and the browser address bar's select-on-focus.

// wxChordTarget finds a revealed number square of g whose unflagged mines
// can all be flagged, flags them, and returns it with a closed safe
// neighbour the chord must open.
func wxChordTarget(g *gwmGame) (sq, safe int, ok bool) {
	for i, c := range g.board {
		if !c.revealed || c.adjacent == 0 {
			continue
		}
		safe = -1
		for _, n := range g.neighbors(i) {
			if !g.board[n].revealed && !g.board[n].mine {
				safe = n
			}
		}
		if safe < 0 {
			continue
		}
		for _, n := range g.neighbors(i) {
			if g.board[n].mine && !g.board[n].flagged {
				g.toggleFlag(n)
			}
		}
		return i, safe, true
	}
	return 0, 0, false
}

func TestE2EWxMineChord(t *testing.T) {
	gwmTestScores(t)
	s := gwmMS
	for _, how := range []string{"middle", "double"} {
		s.game, s.times, s.menuOpen = gwmSeeded("beginner"), nil, false
		tt := gwmTester(func(c *ui.Context) { gwmMineView(c, nil) }, 166, 261)
		s.game.reveal(40, tt.Now())
		tt.Frame()
		sq, safe, ok := wxChordTarget(s.game)
		if !ok {
			t.Fatal("no chord target on the seeded board")
		}
		tt.Frame()
		boxes := tt.FindAll("square")
		if len(boxes) != len(s.game.board) {
			t.Fatalf("%d squares labelled, board has %d", len(boxes), len(s.game.board))
		}
		r := boxes[sq]
		x, y := r.X+r.W/2, r.Y+r.H/2
		if how == "middle" {
			tt.MiddleClickAt(x, y)
		} else {
			tt.ClickAt(x, y)
			tt.Advance(60 * time.Millisecond)
			tt.ClickAt(x, y)
		}
		tt.Frame()
		if !s.game.board[safe].revealed {
			t.Fatalf("%s-click on %d did not chord open %d", how, sq, safe)
		}
		shot(t, tt, "wx-mine-chord-"+how)
	}
}

func TestE2EWxMineMenu(t *testing.T) {
	gwmTestScores(t)
	s := gwmMS
	s.game, s.times, s.menuOpen = gwmSeeded("beginner"), nil, false
	tt := gwmTester(func(c *ui.Context) { gwmMineView(c, nil) }, 166, 261)
	open := func() {
		t.Helper()
		if err := tt.Click("ame"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !s.menuOpen {
			t.Fatalf("menu did not open: %v", tt.Texts())
		}
	}
	open()
	shot(t, tt, "wx-mine-menu")
	// Items act on mousedown (onMouseDown), before any release.
	r, ok := tt.Find("Intermediate")
	if !ok {
		t.Fatalf("no Intermediate: %v", tt.Texts())
	}
	tt.Press(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if s.game.level != "intermediate" {
		t.Fatalf("mousedown did not pick the level: %s", s.game.level)
	}
	tt.Release(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.SetSize(30*16+22, 16*16+117)
	tt.Frame()
	open()
	// A press elsewhere closes it the Game button's onBlur way: 120ms on.
	tt.ClickAt(10, 250)
	tt.Frame()
	if !s.menuOpen {
		t.Fatal("menu closed at once; Electron waits 120ms")
	}
	tt.Advance(130 * time.Millisecond)
	tt.Frame()
	if s.menuOpen {
		t.Fatal("menu still open 130ms after the press outside")
	}
}

func TestE2EWxLonghornControls(t *testing.T) {
	defer func() { gwmNilFlags = gwmWinFlags{} }()
	for _, name := range []string{"longhorn", "longhorn-dark", "win98"} {
		bg := ui.Hex("#dfe8f6")
		if name == "longhorn-dark" {
			bg = ui.Hex("#1a1a1f")
		}
		if name == "win98" {
			bg = ui.Hex("#000080")
		}
		for _, blurred := range []bool{false, true} {
			gwmNilFlags = gwmWinFlags{blurred: blurred}
			tt := gwmTester(func(c *ui.Context) {
				ui.Box(c).Fill().Background(bg).Padding(6).Children(func() { gwmWin98Controls(c, name, nil) })
			}, 70, 28)
			sfx := ""
			if blurred {
				sfx = "-blurred"
			}
			shot(t, tt, "wx-ctl-"+name+sfx)
			if blurred {
				continue
			}
			tt.Move(6+8, 6+7)
			tt.Frame()
			shot(t, tt, "wx-ctl-"+name+"-hover")
			tt.Press(6+8, 6+7)
			tt.Frame()
			shot(t, tt, "wx-ctl-"+name+"-down")
			tt.Release(6+8, 6+7)
		}
	}
}

func TestE2EWxAddressSelect(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	e.wait(t, "dock ready", a.artReady)
	a.artSetTab(artTabPreview)
	a.artSetOpen(true)
	e.idle(1200 * time.Millisecond)
	s := a.artS()
	b := a.bpS()
	w := a.bpWorkspace(s.wsID)
	url := "https://github.com/yetone/alma"
	tab := a.bpOpenURL(w, url, "user")
	w.active = tab.id
	e.idle(1200 * time.Millisecond)
	if b.addr != url {
		t.Fatalf("address %q", b.addr)
	}
	if r, ok := tt.Find(url); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	} else {
		b.addrFocus = true
	}
	e.idle(400 * time.Millisecond)
	shot(t, tt, "wx-bp-addr-selected")
	tt.Type("x")
	e.idle(300 * time.Millisecond)
	if b.addr != "x" {
		t.Fatalf("focusing did not select the address: typing gave %q", b.addr)
	}
}
