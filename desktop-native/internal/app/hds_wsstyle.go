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
// Pinned workspaces always lead in pin order, regardless of sort mode.
// A space's status is its most pressing agent's, as on iOS.
func hdsSortSpaces(snap herdr.Snapshot, by string, pinned ...string) []herdr.Workspace {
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
	if len(pinned) > 0 {
		rank := make(map[string]int, len(pinned))
		for i, id := range pinned {
			if _, exists := rank[id]; !exists {
				rank[id] = i
			}
		}
		wsRank := func(w herdr.Workspace) int {
			best := -1
			if r, ok := rank[w.ID]; ok {
				best = r
			}
			for _, id := range w.Also {
				if r, ok := rank[id]; ok && (best < 0 || r < best) {
					best = r
				}
			}
			return best
		}
		sort.SliceStable(out, func(i, j int) bool {
			ri, rj := wsRank(out[i]), wsRank(out[j])
			if ri >= 0 && rj >= 0 {
				return ri < rj
			}
			return ri >= 0 && rj < 0
		})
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

// hdsWsSpaces is All, then every space, in pin-first + chosen order.
func hdsWsSpaces(snap herdr.Snapshot, by string, pinned ...string) []*herdr.Workspace {
	out := []*herdr.Workspace{nil}
	spaces := hdsSortSpaces(snap, by, pinned...)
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
	pinned := sel.Host != nil && a.hdsIsWorkspacePinned(sel.Host.ID, *ws)
	a.hdsOpenCtx(&hdsCtxMenu{ws: &w, x: bb.X + x, y: bb.Y + y, muted: muted, canMu: sel.State.Muted != nil, pinned: pinned})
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
	hdsWorking(c, p.Foreground.Alpha(0.45), size) // hds_working.go: the rows' working matrix
}

func hdsWsWaitDot(c *ui.Context) ui.Element {
	return ui.Box(c).Size(5, 5).Shrink(0).Radius(2.5).Background(hdsOrange500)
}

func hdsWsBell(c *ui.Context, p *theme.Palette) {
	ui.Icon(c, hdsIBellOff).Size(10, 10).Shrink(0).TextColor(p.Foreground.Alpha(0.32))
}

func hdsWsPin(c *ui.Context, p *theme.Palette) {
	ui.Icon(c, sbIPinFill).Size(9.5, 9.5).Shrink(0).TextColor(p.Foreground.Alpha(0.38))
}

// hdsWsRecordBottom keeps where the filter ends, as the chips' bar does,
// for the header that looks at it.
func (a *App) hdsWsRecordBottom(e ui.Element) {
	if r := e.LayoutBounds(); r.H > 0 {
		a.hds.barBottom, a.hds.barIn = r.Y+r.H, true
	}
}

// ---- Cards ----

// hdsWsDrag is a card on its way to a new place: the others make way as it
// goes, and the drop is one workspace.move, so herdr keeps the order and
// the computer and the phones show the same one. order is the cards' ids
// while it goes, All first and never moved.
type hdsWsDrag struct {
	id     string
	order  []string
	dx, dy float32 // how far the pointer went since the press
	x0, y0 float32 // the card's place when the press began
	moved  bool
}

type (
	hdsWsDragX struct{}
	hdsWsDragY struct{}
	hdsWsBgKey struct{}
)

const (
	hdsWsCardH = 46
	hdsWsGap   = 6
	hdsWsLift  = 1.03 // a dragged card's scale
)

// hdsWsCanMove: a card moves only in herdr's own order, the one a move
// changes, and not while spaces of the same name are folded into one or
// pinned workspaces lead the grid, where a place among the cards is no place
// in herdr's list.
func hdsWsCanMove(sel hdsSel, by string, pinned []string) bool {
	if sel.Store == nil || by != hdsSortHerdr {
		return false
	}
	snap := sel.State.Snapshot
	if len(snap.Workspaces) < 2 {
		return false
	}
	for _, w := range snap.Workspaces {
		if len(w.Also) > 0 {
			return false
		}
		for _, id := range pinned {
			if w.Has(id) {
				return false
			}
		}
	}
	return true
}

// hdsWsInOrder is the cards in order's order; any it doesn't name keep
// theirs, after it.
func hdsWsInOrder(cards []*herdr.Workspace, order []string) []*herdr.Workspace {
	by := map[string]*herdr.Workspace{}
	for _, w := range cards {
		by[hdsWsID(w)] = w
	}
	out := make([]*herdr.Workspace, 0, len(cards))
	seen := map[string]bool{}
	for _, id := range order {
		if w, ok := by[id]; ok && !seen[id] {
			out = append(out, w)
			seen[id] = true
		}
	}
	for _, w := range cards {
		if !seen[hdsWsID(w)] {
			out = append(out, w)
		}
	}
	return out
}

// hdsWsSlot is the place of the grid's i-th card, the grid at g.
func hdsWsSlot(g ui.Rect, i int) (x, y, w float32) {
	w = (g.W - hdsWsGap) / 2
	return g.X + float32(i%2)*(w+hdsWsGap), g.Y + float32(i/2)*(hdsWsCardH+hdsWsGap), w
}

// hdsWsDropAt is the slot of n the dragged card's middle is over: never
// All's, the first.
func hdsWsDropAt(g ui.Rect, n int, cx, cy float32) int {
	row := 0
	if cy > g.Y {
		row = int((cy - g.Y + hdsWsGap/2) / (hdsWsCardH + hdsWsGap))
	}
	col := 0
	if cx >= g.X+g.W/2 {
		col = 1
	}
	return min(max(row*2+col, 1), n-1)
}

// hdsWsMoved is order with id put at slot at.
func hdsWsMoved(order []string, id string, at int) []string {
	out := make([]string, 0, len(order))
	for _, o := range order {
		if o != id {
			out = append(out, o)
		}
	}
	at = min(max(at, 0), len(out))
	return append(out[:at:at], append([]string{id}, out[at:]...)...)
}

// hdsWsSteps are the workspace cards' three fills, from the sidebar up:
// --pill, --pill-hover, --card in light. Dark raises by lightening, so
// there they run --card, --pill, then a step past --pill. That step was
// --accent, the default dark's --pill-hover, but a colour scheme's dark
// accent is its green: the chosen card turned pale green under white
// text (Discord: nian1). A tinted accent gives way to --pill lightened.
func hdsWsSteps(p *theme.Palette) (base, mid, top ui.Color) {
	if !p.Dark {
		base, mid, top = p.Muted, p.Accent, p.Card
		// A theme whose cards are darker than its pills would sink the
		// chosen card below the rest (Discord: Taichi94): it still lifts.
		if lum := func(c ui.Color) int { return int(c.R) + int(c.G) + int(c.B) }; lum(top) < lum(base) {
			base, top = top, base
		}
		return base, mid, top
	}
	top = p.Accent
	if hi, lo := max(top.R, top.G, top.B), min(top.R, top.G, top.B); hi-lo > 16 {
		top = p.Muted.Mix(p.Foreground, 0.06)
	}
	return p.Card, p.Muted, top
}

func (a *App) hdsWsCards(c *ui.Context, p *theme.Palette, sel hdsSel, selected string) {
	s := &a.hds
	snap := sel.State.Snapshot
	stats := hdsWsStats(snap)
	var pinnedWs []string
	if sel.Host != nil {
		pinnedWs = a.hdsPinnedWorkspaces(sel.Host.ID)
	}
	spaces := hdsWsSpaces(snap, s.spaceSort, pinnedWs...)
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
	canMove := hdsWsCanMove(sel, s.spaceSort, pinnedWs)
	if !canMove {
		s.wsDrag = nil
	}
	if d := s.wsDrag; d != nil {
		shown = hdsWsInOrder(shown, d.order)
	}
	col := ui.Column(c.Key("hds-chips")).Shrink(0).Gap(6).Padding(2, 0)
	a.hdsWsRecordBottom(col)
	col.Children(func() {
		// One grid holds every card, so one dragged to another row is
		// still the same card under the pointer.
		grid := ui.Grid(c.Key("wsgrid")).Columns(2).Gap(hdsWsGap)
		g := grid.LayoutBounds()
		ids := make([]string, len(shown))
		for i, w := range shown {
			ids[i] = hdsWsID(w)
		}
		grid.Children(func() {
			for i, w := range shown {
				a.hdsWsCard(c, p, sel, w, selected, stats, canMove && w != nil, g, i, ids)
			}
		})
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

// hdsWsCard is one card, the i-th of the grid at g (last frame's), whose
// cards are ids.
func (a *App) hdsWsCard(c *ui.Context, p *theme.Palette, sel hdsSel, ws *herdr.Workspace, selected string, stats map[string]hdsWsStat, canMove bool, g ui.Rect, i int, ids []string) {
	s := &a.hds
	id, label, title := hdsWsID(ws), i18n.T("herdr.sidebar.all", "All"), i18n.T("herdr.sidebar.all", "All")
	machine := ""
	if ws != nil {
		label = ws.Label
		machine = hdsWsMachine(sel.State.Snapshot, sel.Host, ws)
		title = hdsWsTitle(sel.State.Snapshot, sel.Host, ws)
	}
	on := id == selected
	st := stats[id]
	muted := ws != nil && sel.State.Muted != nil && sel.State.Muted[id]
	pinned := ws != nil && sel.Host != nil && a.hdsIsWorkspacePinned(sel.Host.ID, *ws)
	d := s.wsDrag
	if d != nil && d.id != id {
		d = nil
	}
	lifted := d != nil && d.moved && g.W > 0
	sx, sy, sw := hdsWsSlot(g, i)
	if lifted {
		// Its place stays open where it would land; the card itself goes
		// over the others, under the pointer.
		ui.Box(c.Key("wsslot:" + id)).MinWidth(0).Height(hdsWsCardH)
	}

	// The sidebar's own way of showing the open one: a --pill card until
	// chosen, then the open page's look (--card and its hairline ring). The
	// letter's tile swaps the other way: --card on the pill, --pill on the card.
	b := ui.ButtonBase(c.Key("wscard:"+id)).MinWidth(0).Height(hdsWsCardH).Radius(10).
		Padding(0, 10, 0, 9).Gap(9).AlignItems(ui.Center).Label(title)
	// Dark raises by lightening, so there the steps run --card, --pill,
	// --pill-hover: the chosen card is still the one lifted off the rest.
	hov := b.Hovered() && !lifted
	base, hover, raised := hdsWsSteps(p)
	bg := base
	switch {
	case on || lifted:
		sbOnLook(b, p)
		bg = raised
		if on && !lifted {
			// Lighter than the rest is not enough to tell it apart in every
			// theme (Discord: Taichi94, #F5F5F5 among #FDFDFD): a ring of the
			// text colour marks the chosen one.
			b.Shadow(0, 0, 0, 1.5, p.Foreground.Alpha(0.55))
		}
	case hov:
		bg = hover
	}
	b.Background(fadeColor(b, hdsWsBgKey{}, bg, 200*time.Millisecond))
	if lifted {
		// Over the others, where the pointer has it; let go, it settles
		// from there into its place.
		x, y := d.x0+d.dx, d.y0+d.dy
		b.Absolute().Left(x - g.X).Top(y - g.Y).Width(sw)
		b.Jump(hdsWsDragX{}, x-sx)
		b.Jump(hdsWsDragY{}, y-sy)
		if p.Dark {
			b.Shadow(0, 6, 18, -4, ui.RGBA(0, 0, 0, 0.6)).Shadow(0, 0, 0, .5, ui.RGBA(255, 255, 255, 0.08))
		} else {
			b.Shadow(0, 4, 14, -4, ui.RGBA(0, 0, 0, 0.25)).Shadow(0, 0, 0, .5, ui.RGBA(0, 0, 0, 0.08))
		}
		b.TransformOrigin(.5, .5).Scale(hdsWsLift, hdsWsLift)
	} else {
		// The others make way on the sidebar's spring.
		b.Transition(ui.ElementTransition{Animation: &hdsSpring, Position: true})
		tx, ty := b.Spring(hdsWsDragX{}, 0, hdsSpring.Spring), b.Spring(hdsWsDragY{}, 0, hdsSpring.Spring)
		if tx != 0 || ty != 0 {
			b.Translate(tx, ty)
		} else {
			hdsWsPress(b)
		}
	}
	name, mark, tile := p.Foreground.Alpha(0.78), mgCtlFg(p), raised
	if on {
		name, mark, tile = p.Foreground, p.Foreground, base
	} else if lifted { // raised as the chosen one is, so its tile swaps too
		tile = base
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
				weight := 500
				if on {
					weight = 600
				}
				ui.Text(c, label).Shrink(1).MinWidth(0).FontSize(12.5).FontWeight(weight).LineHeight(1.35).TextColor(name).MaxLines(1).Ellipsis("…")
				if pinned {
					hdsWsPin(c, p)
				}
				if muted {
					hdsWsBell(c, p)
				}
			})
			ui.Row(c).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
				sub := hdsWsTabs(st.tabs)
				if machine != "" {
					sub = machine + " · " + sub
				}
				ui.Text(c, sub).Shrink(1).MinWidth(0).FontSize(10.5).LineHeight(1.35).TextColor(p.Foreground.Alpha(0.38)).MaxLines(1).Ellipsis("…")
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
	if canMove {
		if dx, dy, ok := b.Dragged(); ok {
			if s.wsDrag == nil || s.wsDrag.id != id {
				r := b.LayoutBounds()
				order := append([]string(nil), ids...)
				s.wsDrag = &hdsWsDrag{id: id, order: order, x0: r.X, y0: r.Y}
			}
			d = s.wsDrag
			if lifted { // Dragged counts in the card's own axes, scaled up
				dx, dy = dx*hdsWsLift, dy*hdsWsLift
			}
			d.dx += dx
			d.dy += dy
			if !d.moved && d.dx*d.dx+d.dy*d.dy > 9 {
				d.moved = true
			}
			if d.moved && g.W > 0 {
				at := hdsWsDropAt(g, len(d.order), d.x0+d.dx+sw/2, d.y0+d.dy+hdsWsCardH/2)
				d.order = hdsWsMoved(d.order, id, at)
			}
		} else if d != nil && !b.Pressed() {
			a.hdsWsDrop(sel, *ws)
		}
	}
	if b.Clicked() && time.Since(s.wsDropped) > 300*time.Millisecond && sel.Host != nil {
		a.hdsPickProject(sel, id)
	}
	a.hdsWsMenu(sel, b, ws)
}

// hdsWsDrop lets a card go: one workspace.move to herdr, which the store
// shows at once. The cards may be only some of the spaces (folded): the
// move puts the card before the one now after it, or after the one before.
func (a *App) hdsWsDrop(sel hdsSel, ws herdr.Workspace) {
	s := &a.hds
	d := s.wsDrag
	s.wsDrag = nil
	if d == nil || !d.moved {
		return
	}
	s.wsDropped = time.Now()
	var all, order []string
	for _, w := range sel.State.Snapshot.Workspaces {
		all = append(all, w.ID)
	}
	for _, id := range d.order {
		if id != "" {
			order = append(order, id)
		}
	}
	off, ok := herdr.TabMoveOffset(all, ws.ID, order)
	if !ok || sel.Store == nil {
		return
	}
	st := sel.Store
	go func() {
		if err := st.MoveWorkspace(a.ctx, ws, off); err != nil {
			a.hdsFail("herdr.menu.moveFailed", "Couldn't move it: {{error}}", err)
		}
	}()
}

// ---- Deck ----

func (a *App) hdsWsDeck(c *ui.Context, p *theme.Palette, sel hdsSel, selected string) {
	s := &a.hds
	snap := sel.State.Snapshot
	stats := hdsWsStats(snap)
	spaces := a.hdsWsSpacesOf(sel)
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
		a.hdsPickProject(sel, hdsWsID(spaces[((at+d)%n+n)%n]))
	}
	ws := spaces[at]
	id, label, title := hdsWsID(ws), i18n.T("herdr.sidebar.wsAll", "All workspaces"), i18n.T("herdr.sidebar.wsAll", "All workspaces")
	machine := ""
	if ws != nil {
		label = ws.Label
		machine = hdsWsMachine(snap, sel.Host, ws)
		title = hdsWsTitle(snap, sel.Host, ws)
	}
	st := stats[id]
	muted := ws != nil && sel.State.Muted != nil && sel.State.Muted[id]
	pinned := ws != nil && sel.Host != nil && a.hdsIsWorkspacePinned(sel.Host.ID, *ws)
	const cardH = 80

	col := ui.Column(c.Key("hds-chips")).Shrink(0).Gap(10).Padding(4, 0, 2, 0)
	a.hdsWsRecordBottom(col)
	col.Children(func() {
		ui.Box(c.Key("deck")).FillWidth().Height(cardH + 10).Shrink(0).Children(func() {
			// The cards' steps: the one on top lifted like the open page
			// (--card on its hairline ring), the two under it borderless,
			// sinking back into the sidebar a step at a time.
			base, mid, lifted := hdsWsSteps(p)
			if len(spaces) > 2 {
				ui.Box(c).Absolute().Left(16).Right(16).Top(10).Height(cardH).Radius(10).Background(base).PassThrough()
			}
			if len(spaces) > 1 {
				ui.Box(c).Absolute().Left(8).Right(8).Top(5).Height(cardH).Radius(10).Background(mid).PassThrough()
			}
			b := ui.ButtonBase(c.Key("deckcard")).Absolute().Left(0).Right(0).Top(0).Height(cardH).Radius(10).Label(title).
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
							ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, label).Shrink(1).MinWidth(0).FontSize(16).FontWeight(600).LineHeight(1.3).
									TextColor(p.Foreground).MaxLines(1).Ellipsis("…")
								if pinned {
									hdsWsPin(c, p)
								}
							})
							ui.Text(c, fmt.Sprintf("%02d / %02d", at, len(spaces)-1)).Shrink(0).FontSize(11).FontFeatures("tnum").
								TextColor(mgCtlFg(p)).NoWrap()
						})
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
							meta := p.Foreground.Alpha(0.45)
							if machine != "" {
								ui.Text(c, machine).Shrink(1).MinWidth(0).FontSize(11).LineHeight(1.3).TextColor(meta).MaxLines(1).Ellipsis("…")
							}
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
				pb := ui.ButtonBase(c.Key("pip:"+wid)).Size(10, 12).Justify(ui.Center).AlignItems(ui.Center).Label(hdsWsPipLabel(snap, sel.Host, w))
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
					a.hdsPickProject(sel, wid)
				}
			}
		})
	})
}

func hdsWsPipLabel(snap herdr.Snapshot, host *herdr.Host, ws *herdr.Workspace) string {
	if ws == nil {
		return i18n.T("herdr.sidebar.wsAll", "All workspaces")
	}
	return hdsWsTitle(snap, host, ws)
}

// hdsHasRemoteMachine reports whether any workspace in snap lives on a remote hc machine.
func hdsHasRemoteMachine(snap herdr.Snapshot) bool {
	for i := range snap.Workspaces {
		if snap.Workspaces[i].Machine != "" {
			return true
		}
	}
	return false
}

// hdsWsMachine is the machine tag shown on a project: its own remote hc
// machine name, or this host's name when snap also lists remote hc workspaces
// so same-named folders across machines stay distinct (Discord: royce).
func hdsWsMachine(snap herdr.Snapshot, host *herdr.Host, ws *herdr.Workspace) string {
	if ws == nil {
		return ""
	}
	if ws.Machine != "" {
		return ws.Machine
	}
	if hdsHasRemoteMachine(snap) {
		return hdsHostName(host)
	}
	return ""
}

// hdsWsTitle is ws's display name with its machine when multiple machines exist.
func hdsWsTitle(snap herdr.Snapshot, host *herdr.Host, ws *herdr.Workspace) string {
	if ws == nil {
		return ""
	}
	if m := hdsWsMachine(snap, host, ws); m != "" {
		return ws.Label + " · " + m
	}
	return ws.Label
}
