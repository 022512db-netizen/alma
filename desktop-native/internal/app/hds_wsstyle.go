package app

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The workspace filter above the herdr list comes in three looks, chosen
// from the sidebar's More menu and kept in alma.herdr.workspaceStyle (iOS
// and Android keep agents.workspaceStyle): the wrapped chips, a two-column
// grid of cards, or a deck showing one card at a time. All three are
// quiet: flat fills from the palette, no gradients; colour
// only in the waiting dot.
const (
	hdsWsChips = "chips"
	hdsWsCards = "cards"
	hdsWsDeck  = "deck"

	hdsWsStylePref = "alma.herdr.workspaceStyle"
	// hdsWsCardsFolded is how many cards show before "N more".
	hdsWsCardsFolded = 6
)

var hdsWsCurve = ui.CubicBezier(.23, 1, .32, 1)

func hdsWsStyleOK(s string) bool { return s == hdsWsChips || s == hdsWsCards || s == hdsWsDeck }

// hdsWsStat is what a card says of its space.
type hdsWsStat struct {
	tabs, working int
	waiting       bool
}

// hdsWsStats counts each space's tabs and working agents and finds the
// ones waiting on you; "" is every space together.
func hdsWsStats(snap herdr.Snapshot) map[string]hdsWsStat {
	out := map[string]hdsWsStat{}
	all := hdsWsStat{}
	for _, ws := range snap.Workspaces {
		st := out[ws.ID]
		st.tabs = len(snap.SpaceTabs(ws))
		all.tabs += st.tabs
		out[ws.ID] = st
	}
	for _, pn := range snap.Panes {
		if pn.Agent == "" {
			continue
		}
		w := snap.SpaceOf(pn.WorkspaceID)
		if w == nil {
			continue
		}
		st := out[w.ID]
		switch pn.AgentStatus {
		case herdr.StatusWorking:
			st.working++
			all.working++
		case herdr.StatusBlocked:
			st.waiting = true
			all.waiting = true
		}
		out[w.ID] = st
	}
	all.waiting = false // All is never the one asking
	out[""] = all
	return out
}

func hdsWsTabs(n int) string {
	if n == 1 {
		return i18n.T("herdr.sidebar.wsTabs_one", "{{count}} tab", "count", "1")
	}
	return i18n.T("herdr.sidebar.wsTabs_other", "{{count}} tabs", "count", strconv.Itoa(n))
}

// hdsWsLetter is a space's mark: the first letter of its name, upper-cased.
func hdsWsLetter(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return "·"
	}
	r, _ := utf8.DecodeRuneInString(label)
	return string(unicode.ToUpper(r))
}

// hdsWorkspaces is the filter in the chosen look.
func (a *App) hdsWorkspaces(c *ui.Context, p *theme.Palette, sel hdsSel, selected string) {
	switch a.hds.wsStyle {
	case hdsWsCards:
		a.hdsWsCards(c, p, sel, selected)
	case hdsWsDeck:
		a.hdsWsDeck(c, p, sel, selected)
	default:
		a.hdsWorkspaceBar(c, p, sel, selected)
	}
}

func (a *App) hdsSetWsStyle(v string) {
	a.hds.wsStyle = v
	artPrefSet(hdsWsStylePref, v)
}

// hdsWsStyleItems are the More menu's three looks, the chosen one ticked.
func (a *App) hdsWsStyleItems(c *ui.Context, p *theme.Palette) {
	s := &a.hds
	hdsSection(c, p, i18n.T("herdr.sidebar.wsStyle", "Workspace style"), 3.25)
	cur := s.wsStyle
	if !hdsWsStyleOK(cur) {
		cur = hdsWsChips
	}
	for _, o := range []struct{ v, label string }{
		{hdsWsChips, i18n.T("herdr.sidebar.wsStyleChips", "Chips")},
		{hdsWsCards, i18n.T("herdr.sidebar.wsStyleCards", "Cards")},
		{hdsWsDeck, i18n.T("herdr.sidebar.wsStyleDeck", "Deck")},
	} {
		if hdsPopTick(c, p, "wsstyle-"+o.v, o.label, cur == o.v).Clicked() && s.moreMenu {
			s.moreMenu = false
			a.hdsSetWsStyle(o.v)
		}
	}
}

// The spaces' order, as iOS's Sort Spaces (agents.sortSpaces): as on the
// computer, what needs you first, or by name (Discord: -。-).
const (
	hdsSortHerdr  = ""
	hdsSortStatus = "status"
	hdsSortName   = "name"

	hdsSpaceSortPref = "alma.herdr.sortSpaces"
)

// hdsSpaceSortItems are the More menu's three orders, the chosen one ticked.
func (a *App) hdsSpaceSortItems(c *ui.Context, p *theme.Palette) {
	s := &a.hds
	hdsSection(c, p, i18n.T("herdr.sidebar.sortSpaces", "Sort workspaces"), 3.25)
	for _, o := range []struct{ v, label string }{
		{hdsSortHerdr, i18n.T("herdr.sidebar.sortHerdr", "As on computer")},
		{hdsSortStatus, i18n.T("herdr.sidebar.sortStatus", "Needs you first")},
		{hdsSortName, i18n.T("herdr.sidebar.sortName", "Name")},
	} {
		if hdsPopTick(c, p, "spacesort-"+o.v, o.label, s.spaceSort == o.v).Clicked() && s.moreMenu {
			s.moreMenu = false
			s.spaceSort = o.v
			artPrefSet(hdsSpaceSortPref, o.v)
		}
	}
}

// hdsPopTick is a menu item that is one of a choice: a tick where the
// other items' icons sit, so the words line up.
func hdsPopTick(c *ui.Context, p *theme.Palette, key, label string, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(26).Radius(radiusSm).Padding(0, 6.5).Gap(6.5).AlignItems(ui.Center).Label(label).
		Role(ui.RoleMenuItemRadio).Checked(on)
	if b.Hovered() {
		b.Background(p.Muted)
	}
	b.Children(func() {
		ui.Box(c).Size(13, 13).Shrink(0).Children(func() {
			if on {
				ui.Icon(c, hdsICheck).Size(13, 13).TextColor(p.Foreground.Alpha(0.75))
			}
		})
		ui.Text(c, label).Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
	})
	return b
}

// hdsSortSpaces is the spaces in the chosen order; ties keep herdr's.
// A space's status is its most pressing agent's, as on iOS.
func hdsSortSpaces(snap herdr.Snapshot, by string) []herdr.Workspace {
	out := append([]herdr.Workspace(nil), snap.Workspaces...)
	switch by {
	case hdsSortStatus:
		most := map[string]herdr.AgentStatus{}
		for _, pn := range snap.Panes {
			if pn.Agent == "" {
				continue
			}
			w := snap.SpaceOf(pn.WorkspaceID)
			if w == nil {
				continue
			}
			if cur, ok := most[w.ID]; !ok || herdr.CompareStatus(pn.AgentStatus, cur) < 0 {
				most[w.ID] = pn.AgentStatus
			}
		}
		of := func(id string) herdr.AgentStatus {
			if st, ok := most[id]; ok {
				return st
			}
			return herdr.StatusUnknown
		}
		sort.SliceStable(out, func(i, j int) bool { return herdr.CompareStatus(of(out[i].ID), of(out[j].ID)) < 0 })
	case hdsSortName:
		sort.SliceStable(out, func(i, j int) bool { return hdsNameLess(out[i].Label, out[j].Label) })
	}
	return out
}

// hdsNameLess orders names as Finder does: case aside, digit runs by value.
func hdsNameLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		ra, na := utf8.DecodeRuneInString(a)
		rb, nb := utf8.DecodeRuneInString(b)
		if unicode.IsDigit(ra) && unicode.IsDigit(rb) {
			da, db := hdsDigits(a), hdsDigits(b)
			ta, tb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(ta) != len(tb) {
				return len(ta) < len(tb)
			}
			if ta != tb {
				return ta < tb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if ra != rb {
			return ra < rb
		}
		a, b = a[na:], b[nb:]
	}
	return a == "" && b != ""
}

func hdsDigits(s string) string {
	for i, r := range s {
		if !unicode.IsDigit(r) {
			return s[:i]
		}
	}
	return s
}

// hdsWsSpaces is All, then every space, in the chosen order.
func hdsWsSpaces(snap herdr.Snapshot, by string) []*herdr.Workspace {
	out := []*herdr.Workspace{nil}
	spaces := hdsSortSpaces(snap, by)
	for i := range spaces {
		out = append(out, &spaces[i])
	}
	return out
}

func hdsWsID(ws *herdr.Workspace) string {
	if ws == nil {
		return ""
	}
	return ws.ID
}

// hdsWsMenu opens a space's context menu, as its chip's.
func (a *App) hdsWsMenu(sel hdsSel, b ui.Element, ws *herdr.Workspace) {
	if ws == nil || !b.RightClicked() {
		return
	}
	bb := b.Bounds()
	x, y, _ := b.PointerPosition()
	w := *ws
	muted := sel.State.Muted != nil && sel.State.Muted[ws.ID]
	a.hdsOpenCtx(&hdsCtxMenu{ws: &w, x: bb.X + x, y: bb.Y + y, muted: muted, canMu: sel.State.Muted != nil})
}

// hdsWsPress is a card's press: a little smaller while held.
func hdsWsPress(b ui.Element) {
	sc := float32(1)
	if b.Pressed() {
		sc = .97
	}
	if sc = fadeValue(b, scaleKey{}, sc, 140*time.Millisecond); sc != 1 {
		b.TransformOrigin(.5, .5).Scale(sc, sc)
	}
}

func hdsWsSpin(c *ui.Context, p *theme.Palette, size float32) {
	ic := ui.Icon(c, siLoaderCircle).Size(size, size).Shrink(0).TextColor(p.Foreground.Alpha(0.45))
	g4Spin(ic, ic)
}

func hdsWsWaitDot(c *ui.Context) ui.Element {
	return ui.Box(c).Size(5, 5).Shrink(0).Radius(2.5).Background(hdsOrange500)
}

func hdsWsBell(c *ui.Context, p *theme.Palette) {
	ui.Icon(c, hdsIBellOff).Size(10, 10).Shrink(0).TextColor(p.Foreground.Alpha(0.32))
}

// hdsWsRecordBottom keeps where the filter ends, as the chips' bar does,
// for the header that looks at it.
func (a *App) hdsWsRecordBottom(e ui.Element) {
	if r := e.LayoutBounds(); r.H > 0 {
		a.hds.barBottom, a.hds.barIn = r.Y+r.H, true
	}
}

// ---- Cards ----

func (a *App) hdsWsCards(c *ui.Context, p *theme.Palette, sel hdsSel, selected string) {
	s := &a.hds
	snap := sel.State.Snapshot
	stats := hdsWsStats(snap)
	spaces := hdsWsSpaces(snap, s.spaceSort)
	shown := spaces
	more := 0
	if !s.wsCardsOpen && len(spaces) > hdsWsCardsFolded {
		shown = append([]*herdr.Workspace{}, spaces[:hdsWsCardsFolded]...)
		in := false
		for _, w := range shown {
			if hdsWsID(w) == selected {
				in = true
			}
		}
		if !in {
			for _, w := range spaces {
				if hdsWsID(w) == selected {
					shown[hdsWsCardsFolded-1] = w
				}
			}
		}
		more = len(spaces) - hdsWsCardsFolded
	}
	col := ui.Column(c.Key("hds-chips")).Shrink(0).Gap(6).Padding(2, 0)
	a.hdsWsRecordBottom(col)
	col.Children(func() {
		for i := 0; i < len(shown); i += 2 {
			ui.Row(c.Key(fmt.Sprintf("wsrow-%d", i/2))).FillWidth().Gap(6).Children(func() {
				a.hdsWsCard(c, p, sel, shown[i], selected, stats)
				if i+1 < len(shown) {
					a.hdsWsCard(c, p, sel, shown[i+1], selected, stats)
				} else {
					// The card's own padding: with a zero basis the row
					// shares out what padding leaves, so a bare spacer let
					// the odd card out run wider than the ones above it.
					ui.Box(c).Grow(1).Shrink(1).Basis(0).MinWidth(0).Padding(hdsWsCardPad...)
				}
			})
		}
		if more > 0 || s.wsCardsOpen && len(spaces) > hdsWsCardsFolded {
			label := i18n.T("herdr.sidebar.wsLess", "Show less")
			if !s.wsCardsOpen {
				label = i18n.T("herdr.sidebar.wsMore", "{{count}} more", "count", strconv.Itoa(more))
			}
			b := ui.ButtonBase(c.Key("wsmore")).AlignSelf(ui.Center).Height(22).Padding(0, 8).Radius(radiusSm).Label(label)
			fg := p.Foreground.Alpha(0.42)
			if b.Hovered() {
				fg = p.Foreground.Alpha(0.75)
			}
			fg = fadeColor(b, fgKey{}, fg, hoverDuration)
			b.Children(func() {
				ui.Text(c, label).FontSize(11.5).LineHeight(1.4).TextColor(fg).NoWrap()
			})
			if b.Clicked() {
				s.wsCardsOpen = !s.wsCardsOpen
			}
		}
	})
}

// hdsWsCardPad is a card's padding, which an odd row's spacer takes too.
var hdsWsCardPad = []float32{0, 10, 0, 9}

func (a *App) hdsWsCard(c *ui.Context, p *theme.Palette, sel hdsSel, ws *herdr.Workspace, selected string, stats map[string]hdsWsStat) {
	id, label := hdsWsID(ws), i18n.T("herdr.sidebar.all", "All")
	if ws != nil {
		label = ws.Label
	}
	on := id == selected
	st := stats[id]
	muted := ws != nil && sel.State.Muted != nil && sel.State.Muted[id]

	// The sidebar's own way of showing the open one: a --pill card until
	// chosen, then the open page's look (--card and its hairline ring). The
	// letter's tile swaps the other way: --card on the pill, --pill on the card.
	b := ui.ButtonBase(c.Key("wscard:" + id)).Grow(1).Shrink(1).Basis(0).MinWidth(0).Height(46).Radius(10).
		Padding(hdsWsCardPad...).Gap(9).AlignItems(ui.Center).Label(label)
	// Dark raises by lightening, so there the steps run --card, --pill,
	// --pill-hover: the chosen card is still the one lifted off the rest.
	hov := b.Hovered()
	base, hover, lifted := p.Muted, p.Accent, p.Card
	if p.Dark {
		base, hover, lifted = p.Card, p.Muted, p.Accent
	}
	switch {
	case on:
		sbOnLook(b, p)
		b.Background(lifted)
	case hov:
		b.Background(hover)
	default:
		b.Background(base)
	}
	b.Transition(colorFade(200 * time.Millisecond))
	hdsWsPress(b)
	name, mark, tile := p.Foreground.Alpha(0.78), mgCtlFg(p), lifted
	if on {
		name, mark, tile = p.Foreground, p.Foreground, base
	}
	name = fadeColor(b, fgKey{}, name, 200*time.Millisecond)
	logo := a.hdsWsIcon(sel, id) // hds_wsicons.go: the project's own logo
	b.Children(func() {
		mk := ui.Box(c.Key("wsmark:"+id)).Size(22, 22).Shrink(0).Radius(6).Justify(ui.Center).AlignItems(ui.Center)
		if logo == nil { // a logo goes without the tile, as a project's in the sidebar
			mk.Background(tile).Transition(colorFade(200 * time.Millisecond))
		}
		mk.Children(func() {
			if logo != nil {
				ui.Image(c, logo).Size(22, 22).Fit(ui.Contain).Radius(5)
				return
			}
			if ws == nil {
				ui.Icon(c, hdsILayers).Size(11, 11).TextColor(mark)
				return
			}
			ui.Text(c, hdsWsLetter(label)).FontSize(11).FontWeight(600).LineHeight(1).TextColor(mark).NoWrap()
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).Shrink(1).MinWidth(0).FontSize(12.5).FontWeight(500).LineHeight(1.35).TextColor(name).MaxLines(1).Ellipsis("…")
				if muted {
					hdsWsBell(c, p)
				}
			})
			ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Text(c, hdsWsTabs(st.tabs)).Shrink(1).MinWidth(0).FontSize(10.5).LineHeight(1.35).TextColor(p.Foreground.Alpha(0.38)).MaxLines(1).Ellipsis("…")
				if st.working > 0 {
					hdsWsSpin(c, p, 9)
					ui.Text(c, strconv.Itoa(st.working)).Shrink(0).FontSize(10.5).LineHeight(1.35).TextColor(p.Foreground.Alpha(0.38)).NoWrap()
				}
			})
		})
		if st.waiting {
			hdsWsWaitDot(c).Absolute().Top(8).Right(8).PassThrough()
		}
	})
	if b.Clicked() && sel.Host != nil {
		a.hdsSetProject(sel.Host.ID, id)
	}
	a.hdsWsMenu(sel, b, ws)
}

// ---- Deck ----

func (a *App) hdsWsDeck(c *ui.Context, p *theme.Palette, sel hdsSel, selected string) {
	s := &a.hds
	snap := sel.State.Snapshot
	stats := hdsWsStats(snap)
	spaces := hdsWsSpaces(snap, s.spaceSort)
	at := 0
	for i, w := range spaces {
		if hdsWsID(w) == selected {
			at = i
		}
	}
	step := func(d int) {
		if sel.Host == nil || len(spaces) == 0 {
			return
		}
		n := len(spaces)
		a.hdsSetProject(sel.Host.ID, hdsWsID(spaces[((at+d)%n+n)%n]))
	}
	ws := spaces[at]
	id, label := hdsWsID(ws), i18n.T("herdr.sidebar.wsAll", "All workspaces")
	if ws != nil {
		label = ws.Label
	}
	st := stats[id]
	muted := ws != nil && sel.State.Muted != nil && sel.State.Muted[id]
	const cardH = 80

	col := ui.Column(c.Key("hds-chips")).Shrink(0).Gap(10).Padding(4, 0, 2, 0)
	a.hdsWsRecordBottom(col)
	col.Children(func() {
		ui.Box(c.Key("deck")).FillWidth().Height(cardH + 10).Shrink(0).Children(func() {
			// The cards' steps: the one on top lifted like the open page
			// (--card on its hairline ring), the two under it borderless,
			// sinking back into the sidebar a step at a time.
			base, mid, lifted := p.Muted, p.Accent, p.Card
			if p.Dark {
				base, mid, lifted = p.Card, p.Muted, p.Accent
			}
			if len(spaces) > 2 {
				ui.Box(c).Absolute().Left(16).Right(16).Top(10).Height(cardH).Radius(10).Background(base).PassThrough()
			}
			if len(spaces) > 1 {
				ui.Box(c).Absolute().Left(8).Right(8).Top(5).Height(cardH).Radius(10).Background(mid).PassThrough()
			}
			b := ui.ButtonBase(c.Key("deckcard")).Absolute().Left(0).Right(0).Top(0).Height(cardH).Radius(10).Label(label).
				Padding(12, 14, 11, 14).Justify(ui.SpaceBetween)
			sbOnLook(b, p)
			b.Background(lifted)
			hdsWsPress(b)
			b.Children(func() {
				// Keyed by the space, so a new card fades in, rising a little.
				ui.Column(c.Key("face:" + id)).FillWidth().FillHeight().Justify(ui.SpaceBetween).
					Transition(ui.ElementTransition{Enter: &ui.Motion{Y: 4, Animation: &ui.Animation{Duration: 220 * time.Millisecond, Ease: hdsWsCurve}}}).
					Children(func() {
						ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Baseline).Children(func() {
							ui.Text(c, label).Grow(1).Shrink(1).MinWidth(0).FontSize(16).FontWeight(600).LineHeight(1.3).
								TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
							ui.Text(c, fmt.Sprintf("%02d / %02d", at, len(spaces)-1)).Shrink(0).FontSize(11).FontFeatures("tnum").
								TextColor(mgCtlFg(p)).NoWrap()
						})
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
							meta := p.Foreground.Alpha(0.45)
							ui.Text(c, hdsWsTabs(st.tabs)).Shrink(0).FontSize(11).LineHeight(1.3).TextColor(meta).NoWrap()
							if st.working > 0 {
								ui.Row(c).Shrink(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
									hdsWsSpin(c, p, 10)
									ui.Text(c, i18n.T("herdr.sidebar.wsWorking", "{{count}} working", "count", strconv.Itoa(st.working))).Shrink(1).MinWidth(0).
										FontSize(11).LineHeight(1.3).TextColor(meta).MaxLines(1).Ellipsis("…")
								})
							}
							if st.waiting {
								ui.Row(c).Shrink(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
									hdsWsWaitDot(c)
									ui.Text(c, i18n.T("herdr.sidebar.needsYou", "Needs you")).Shrink(1).MinWidth(0).
										FontSize(11).LineHeight(1.3).TextColor(meta).MaxLines(1).Ellipsis("…")
								})
							}
							if muted {
								hdsWsBell(c, p)
							}
						})
					})
			})
			// A sideways swipe deals the next card, or the one before.
			if dx, _, ok := b.Dragged(); ok {
				s.deckDX += dx
			}
			if vx, _, ok := b.DragEnded(); ok {
				switch {
				case s.deckDX < -24 || vx < -400:
					step(1)
				case s.deckDX > 24 || vx > 400:
					step(-1)
				}
				s.deckDX = 0
			}
			switch {
			case b.Focused() && c.Shortcut(0, ui.KeyRight):
				step(1)
			case b.Focused() && c.Shortcut(0, ui.KeyLeft):
				step(-1)
			case b.Clicked():
				step(1)
			}
			a.hdsWsMenu(sel, b, ws)
		})
		// The pips: one per space, the open one long, the waiting ones warm.
		ui.Row(c.Key("pips")).AlignSelf(ui.Center).Gap(2).AlignItems(ui.Center).Children(func() {
			for i, w := range spaces {
				wid := hdsWsID(w)
				pb := ui.ButtonBase(c.Key("pip:"+wid)).Size(10, 12).Justify(ui.Center).AlignItems(ui.Center).Label(hdsWsPipLabel(w))
				col := p.Foreground.Alpha(0.16)
				wdt := float32(4)
				switch {
				case i == at:
					col, wdt = p.Foreground.Alpha(0.6), 12
				case stats[wid].waiting:
					col = hdsOrange500
				case pb.Hovered():
					col = p.Foreground.Alpha(0.35)
				}
				if i == at {
					pb.Width(16)
				}
				wdt = pb.AnimateWith("w", wdt, 200*time.Millisecond, ui.CubicBezier(.77, 0, .175, 1))
				col = fadeColor(pb, fgKey{}, col, 200*time.Millisecond)
				pb.Children(func() {
					ui.Box(c).Height(4).Width(wdt).Radius(2).Background(col)
				})
				if pb.Clicked() && sel.Host != nil {
					a.hdsSetProject(sel.Host.ID, wid)
				}
			}
		})
	})
}

func hdsWsPipLabel(ws *herdr.Workspace) string {
	if ws == nil {
		return i18n.T("herdr.sidebar.wsAll", "All workspaces")
	}
	return ws.Label
}
