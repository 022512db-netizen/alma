//go:build e2e

package app

// The workspace filter's three looks (hds_wsstyle.go), chosen from the
// sidebar's More menu: chips, a grid of cards that folds after six, and a
// deck that deals the next space on a click.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func hdsWsStyleSnapshot(s string) string {
	var snap map[string]any
	if err := json.Unmarshal([]byte(s), &snap); err != nil {
		panic(err)
	}
	wss, _ := snap["workspaces"].([]any)
	tabs, _ := snap["tabs"].([]any)
	panes, _ := snap["panes"].([]any)
	for i, w := range []struct{ label, status string }{
		{"herdr", "working"}, {"magpie", "blocked"}, {"mygo", "idle"}, {"website", "working"}, {"relay", "idle"}, {"tokenspeed", "idle"}, {"atlas", "idle"},
	} {
		ws, tab, pane := fmt.Sprintf("w%d", i+2), fmt.Sprintf("t%d", i+10), fmt.Sprintf("p%d", i+10)
		wss = append(wss, map[string]any{"workspace_id": ws, "label": w.label, "tab_count": 1})
		tabs = append(tabs, map[string]any{"tab_id": tab, "workspace_id": ws, "number": 1, "label": "claude", "agent_status": w.status})
		panes = append(panes, map[string]any{"pane_id": pane, "workspace_id": ws, "tab_id": tab, "cwd": "/Users/me/code/" + w.label,
			"agent": "claude", "agent_status": w.status, "terminal_title_stripped": "Work on " + w.label,
			"agent_session": map[string]any{"agent": "claude", "kind": "session", "value": "s-" + pane}})
	}
	snap["workspaces"], snap["tabs"], snap["panes"] = wss, tabs, panes
	b, _ := json.Marshal(snap)
	return string(b)
}

func testE2EHdsWsStyle(t *testing.T, dark bool) {
	scheme := map[bool]string{false: "light", true: "dark"}[dark]
	hdcE2ESnapshot = hdsWsStyleSnapshot
	// herdr and magpie have logos of their own; the rest keep the letter.
	png := func(b []byte) string { return `"data:image/png;base64,` + base64.StdEncoding.EncodeToString(b) + `"` }
	hdcFakeWsIcons = `{"icons":{"w2":` + png(hdsHerdrPNG) + `,"w3":` + png(hdsAlmaPNG) + `}}`
	t.Cleanup(func() { hdcE2ESnapshot, hdcFakeWsIcons = nil, "" })
	e := hdcE2ESetup(t, dark)
	tt := e.tt
	a := e.a
	tt.Frame()
	e.until(t, "the spaces", func() bool { return tt.HasText("atlas") })
	tt.Move(640, 5)
	e.idle(600 * time.Millisecond)
	if a.hds.wsStyle != hdsWsChips {
		t.Fatalf("style %q, want chips by default", a.hds.wsStyle)
	}
	shot(t, tt, "hds-ws-chips-"+scheme)

	pick := func(label, want string) {
		t.Helper()
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		e.idle(400 * time.Millisecond)
		if !tt.HasText("Workspace style") {
			t.Fatalf("no style section in More: %q", tt.Texts())
		}
		shot(t, tt, "hds-ws-menu-"+want+"-"+scheme)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		e.idle(600 * time.Millisecond)
		if a.hds.wsStyle != want {
			t.Fatalf("style %q, want %q", a.hds.wsStyle, want)
		}
		var saved string
		artPrefGet(hdsWsStylePref, &saved)
		if saved != want {
			t.Fatalf("saved %q, want %q", saved, want)
		}
	}

	// Cards: All and five spaces, then "3 more".
	pick("Cards", hdsWsCards)
	if !tt.HasText("3 more") {
		t.Fatalf("no fold: %q", tt.Texts())
	}
	// The workspaces' own logos (hds_wsicons.go) in place of their letters.
	e.until(t, "the logos", func() bool {
		for _, h := range a.hds.wsIcons {
			if len(h.byWs) == 2 {
				return true
			}
		}
		return false
	})
	if a.hdsWsIcon(a.hdsSelected(), "w3") == nil || a.hdsWsIcon(a.hdsSelected(), "w4") != nil {
		t.Fatal("magpie should show its logo and mygo its letter")
	}
	tt.Move(640, 5)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-ws-cards-"+scheme)
	if err := tt.Click("3 more"); err != nil {
		t.Fatal(err)
	}
	e.idle(500 * time.Millisecond)
	if !tt.HasText("atlas") || !tt.HasText("Show less") {
		t.Fatalf("unfolded grid: %q", tt.Texts())
	}
	// Nine cards (the fixture's own space too): the odd one out, alone on the last row, is as wide as
	// the cards above it.
	var cards []ui.Rect
	for _, l := range []string{"All", "herdr", "magpie", "mygo", "website", "relay", "tokenspeed", "atlas"} {
		for _, r := range tt.FindAll(l) {
			if r.H > 44 && r.H < 48 { // the card, not its title or the space's row below
				cards = append(cards, r)
			}
		}
	}
	if len(cards) < 8 {
		t.Fatalf("%d cards, want 8: %+v", len(cards), cards)
	}
	for _, r := range cards[1:] {
		if r.W < cards[0].W-0.5 || r.W > cards[0].W+0.5 {
			t.Fatalf("cards of different widths: %+v", cards)
		}
	}
	tt.Move(640, 5)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-ws-cards-open-"+scheme)
	if err := tt.Click("magpie"); err != nil {
		t.Fatal(err)
	}
	e.idle(500 * time.Millisecond)
	shot(t, tt, "hds-ws-cards-magpie-"+scheme)

	// Deck: the chosen space on top; a click deals the next one.
	pick("Deck", hdsWsDeck)
	r := e.find(t, "magpie")
	if !tt.HasText("03 / 08") {
		t.Fatalf("no index on the deck: %q", tt.Texts())
	}
	tt.Move(640, 5)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-ws-deck-"+scheme)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.idle(500 * time.Millisecond)
	if !tt.HasText("04 / 08") || !tt.HasText("mygo") {
		t.Fatalf("the click dealt no next card: %q", tt.Texts())
	}
	tt.Move(640, 5)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-ws-deck-next-"+scheme)

	// And back to the chips.
	pick("Chips", hdsWsChips)

	// Sort workspaces: what waits on you first, then back to the
	// computer's order (Discord: -。-).
	before := func(x, y string) bool {
		t.Helper()
		rx, ry := e.find(t, x), e.find(t, y)
		return rx.Y < ry.Y-1 || (rx.Y <= ry.Y+1 && rx.X < ry.X)
	}
	if !before("herdr", "magpie") {
		t.Fatal("the chips aren't in the computer's order")
	}
	sortBy := func(label, want string) {
		t.Helper()
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		e.idle(400 * time.Millisecond)
		if !tt.HasText("Sort workspaces") {
			t.Fatalf("no sort section in More: %q", tt.Texts())
		}
		shot(t, tt, "hds-ws-sortmenu-"+want+"-"+scheme)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		e.idle(600 * time.Millisecond)
		if a.hds.spaceSort != want {
			t.Fatalf("sort %q, want %q", a.hds.spaceSort, want)
		}
		var saved string
		artPrefGet(hdsSpaceSortPref, &saved)
		if saved != want {
			t.Fatalf("saved %q, want %q", saved, want)
		}
	}
	sortBy("Needs you first", hdsSortStatus)
	if !before("magpie", "herdr") || !before("website", "mygo") {
		t.Fatalf("magpie waits on you but isn't first: %q", tt.Texts())
	}
	tt.Move(640, 5)
	e.idle(300 * time.Millisecond)
	shot(t, tt, "hds-ws-chips-sorted-"+scheme)
	sortBy("As on computer", hdsSortHerdr)
	if !before("herdr", "magpie") {
		t.Fatal("the computer's order didn't come back")
	}
}

func TestE2EHdsWsStyleLight(t *testing.T) { testE2EHdsWsStyle(t, false) }
func TestE2EHdsWsStyleDark(t *testing.T)  { testE2EHdsWsStyle(t, true) }
