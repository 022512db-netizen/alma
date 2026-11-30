package app

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// GTDSidebar.tsx: the favorites, the five statuses and the labels, each a
// collapsible section of threads; Select Mode with batch actions.

type sbGtdStatus struct {
	id      string
	icon    *ui.SVG
	key, en string
}

var sbGtdStatuses = []sbGtdStatus{
	{"inbox", sbIInbox, "sidebar.gtd.inbox", "Inbox"},
	{"todo", sbIListTodo, "sidebar.gtd.todo", "To Do"},
	{"in_progress", sbIClock, "sidebar.gtd.inProgress", "In Progress"},
	{"done", sbICircleCheck, "sidebar.gtd.done", "Done"},
	{"archived", sbIArchive, "sidebar.gtd.archived", "Archived"},
}

// sbICompass is Lucide's Compass (Have Alma read this conversation).
var sbICompass = lucide(`<path d="m16.24 7.76-1.804 5.411a2 2 0 0 1-1.265 1.265L7.76 16.24l1.804-5.411a2 2 0 0 1 1.265-1.265z"/><circle cx="12" cy="12" r="10"/>`)

// MAX_THREADS_PER_SECTION: more rows hide behind "Show N more".
const sbGtdMaxRows = 20

const (
	sbGKSection = iota // STATUS / LABELS
	sbGKHeader         // a collapsible section header
	sbGKRow            // a thread
	sbGKMore           // Show N more / Show less
)

// sbGtdItem is one virtual row of the GTD list.
type sbGtdItem struct {
	key   any
	kind  int
	sec   string // the sectionKey: favorites, status-<id>, label-<id>
	title string
	icon  *ui.SVG
	amber bool   // the favorites header's amber star
	color string // a label header's dot
	count int
	open  bool
	ti    int // the thread, as an index into a.threads
	flat  int // its index in the flat list of shown rows
	more  int // hidden rows behind Show more
	exp   bool
}

// sbGtdMenuState is an open label-header or Labels menu: labelID ""
// offers Add Label.
type sbGtdMenuState struct {
	labelID string
	x, y    float32
}

func sbSameLabels(a, b []api.UISThreadLabel) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Color != b[i].Color {
			return false
		}
	}
	return true
}

// sbGtdOpen reports a section's open state (closed unless saved open).
func (a *App) sbGtdOpen(sec string) bool {
	o := a.sb.gtdOpen
	switch {
	case sec == "favorites":
		return o["favorites"]
	case strings.HasPrefix(sec, "status-"):
		return o[sec[len("status-"):]]
	case strings.HasPrefix(sec, "label-"):
		return o["label:"+sec[len("label-"):]]
	}
	return false
}

// sbGtdBuild flattens the sections into items, cached on the thread
// slice, the labels, the saved sections and the Show more states.
func (a *App) sbGtdBuild() {
	s := &a.sb
	labels := a.sbSortedLabels()
	k := sbProjKey{vis: a.sbVisKeyNow(), labels: len(labels), settings: s.settingsVer, rev: s.gtdRev}
	if k == s.gtdKey && s.gtdItems != nil && sbSameLabels(s.gtdLabels, labels) {
		return
	}
	s.gtdKey = k
	s.gtdLabels = append(s.gtdLabels[:0], labels...)

	var pinnedFav, fav []int
	byStatus := map[string][]int{}
	byLabel := map[string][]int{}
	known := map[string]bool{}
	for _, lb := range labels {
		known[lb.ID] = true
	}
	updated := map[int]int64{}
	for _, ti := range a.sbVisible() {
		t := &a.threads[ti]
		if t.IsFavorited {
			updated[ti] = sbParseTime(t.UpdatedAt).UnixMilli()
			if t.IsFavoritePinned {
				pinnedFav = append(pinnedFav, ti)
			} else {
				fav = append(fav, ti)
			}
		}
		m := sbThreadMeta(t)
		byStatus[m.GtdStatus] = append(byStatus[m.GtdStatus], ti)
		for _, id := range m.LabelIDs {
			if known[id] {
				byLabel[id] = append(byLabel[id], ti)
			}
		}
	}
	order := func(ti int) float64 {
		if o := a.threads[ti].FavoritePinnedOrder; o != nil {
			return *o
		}
		return 0
	}
	byTime := func(x, y int) int {
		if d := updated[y] - updated[x]; d != 0 {
			if d > 0 {
				return 1
			}
			return -1
		}
		return strings.Compare(a.threads[x].ID, a.threads[y].ID)
	}
	sort.SliceStable(pinnedFav, func(i, j int) bool {
		x, y := pinnedFav[i], pinnedFav[j]
		if ox, oy := order(x), order(y); ox != oy {
			return ox > oy
		}
		return byTime(x, y) < 0
	})
	sort.SliceStable(fav, func(i, j int) bool { return byTime(fav[i], fav[j]) < 0 })

	items := s.gtdItems[:0]
	flat := s.gtdFlat[:0]
	rows := func(list []int, sec string) {
		exp := s.gtdMore[sec]
		n := len(list)
		if !exp {
			n = min(n, sbGtdMaxRows)
		}
		for _, ti := range list[:n] {
			items = append(items, sbGtdItem{key: sec + "-thread-" + a.threads[ti].ID, kind: sbGKRow, sec: sec, ti: ti, flat: len(flat)})
			flat = append(flat, ti)
		}
		if len(list) > sbGtdMaxRows {
			items = append(items, sbGtdItem{key: sec + "-show-more", kind: sbGKMore, sec: sec, more: len(list) - sbGtdMaxRows, exp: exp})
		}
	}
	if nf := len(pinnedFav) + len(fav); nf > 0 {
		open := a.sbGtdOpen("favorites")
		items = append(items, sbGtdItem{key: "favorites", kind: sbGKHeader, sec: "favorites", title: i18n.T("sidebar.gtd.favorites", "Favorites"), icon: luStar, amber: true, count: nf, open: open})
		if open {
			if len(pinnedFav) > 0 {
				rows(pinnedFav, "favorites-pinned")
			}
			if len(fav) > 0 {
				rows(fav, "favorites")
			}
		}
	}
	items = append(items, sbGtdItem{key: "status-section-header", kind: sbGKSection, title: i18n.T("sidebar.gtd.status", "Status")})
	for _, st := range sbGtdStatuses {
		list := byStatus[st.id]
		if len(list) == 0 {
			continue
		}
		sec := "status-" + st.id
		open := a.sbGtdOpen(sec)
		items = append(items, sbGtdItem{key: sec, kind: sbGKHeader, sec: sec, title: i18n.T(st.key, st.en), icon: st.icon, count: len(list), open: open})
		if open {
			rows(list, sec)
		}
	}
	items = append(items, sbGtdItem{key: "labels-section-header", kind: sbGKSection, sec: "labels", title: i18n.T("sidebar.gtd.labels", "Labels")})
	for _, lb := range labels {
		list := byLabel[lb.ID]
		sec := "label-" + lb.ID
		open := a.sbGtdOpen(sec)
		items = append(items, sbGtdItem{key: sec, kind: sbGKHeader, sec: sec, title: lb.Name, icon: sbITag, color: lb.Color, count: len(list), open: open})
		if open && len(list) > 0 {
			rows(list, sec)
		}
	}
	s.gtdItems, s.gtdFlat = items, flat
}

// sbGtdToggle opens or closes a section and saves gtdSidebarSections.
func (a *App) sbGtdToggle(sec string) {
	s := &a.sb
	cur := map[string]any{}
	if u := a.sbUI(); u != nil {
		if m, ok := u["gtdSidebarSections"].(map[string]any); ok {
			for k, v := range m {
				cur[k] = v
			}
		}
	}
	open := !a.sbGtdOpen(sec)
	switch {
	case sec == "favorites":
		cur["favorites"] = open
		s.gtdOpen["favorites"] = open
	case strings.HasPrefix(sec, "status-"):
		id := sec[len("status-"):]
		cur[id] = open
		s.gtdOpen[id] = open
	case strings.HasPrefix(sec, "label-"):
		id := sec[len("label-"):]
		lm := map[string]any{}
		if m, ok := cur["labels"].(map[string]any); ok {
			for k, v := range m {
				lm[k] = v
			}
		}
		lm[id] = open
		cur["labels"] = lm
		s.gtdOpen["label:"+id] = open
	default:
		return
	}
	s.gtdRev++
	a.sbSaveUI(map[string]any{"gtdSidebarSections": cur})
}

// sbGtdCard is the GTD card: the strip, the selection header, the list,
// and the batch bar or the footer.
func (a *App) sbGtdCard(c *ui.Context, p *theme.Palette, op float32) {
	s := &a.sb
	collapsed := !a.sidebarShown
	card := ui.Column(c.Key("sbCard")).Absolute().Left(sidebarMargin).Top(sidebarMargin).Bottom(sidebarMargin).Width(s.width).
		Background(p.Card).Border(1, p.CardEdge).Radius(n1WindowCardRadius()).
		Clip()
	sbCardShadow(card, p)
	w3Card(card) // w3_retro.go: the flush Explorer pane
	sbFlat(card, p, a.sb.width)
	if op < 1 {
		card.Opacity(op)
	}
	card.Children(func() {
		ui.Box(c).Height(39).Shrink(0).DragWindow()
		if !collapsed {
			a.hdsToggle(c, p, 0) // Alma/Herdr (hds_toggle.go)
			a.rcHostBar(c, p)    // whose chat: this computer or another (rc_host.go)
		}
		if collapsed {
			ui.Box(c).Grow(1)
			a.sbResizeHandle(c, p)
			return
		}
		a.sbGtdBuild()
		if a.selectMode {
			a.sbGtdSelectHeader(c, p)
		}
		if !a.selectMode && a.sb.pers.ti >= 0 {
			ui.Box(c).Shrink(0).Padding(6.5, 6.5, 0, 6.5).Children(func() { a.sbPersonalCard(c, p) }) // sidebar_personal.go
		}
		menuBefore := s.menu
		gtdBefore := s.gtdMenu
		area := ui.Column(c.Key("sbGtdArea")).Grow(1).MinHeight(0)
		area.Children(func() {
			g := &s.gtdGlide
			g.begin(p, mgRowRadius) // the sliding selection (mg_glide.go)
			s.glideIn = g
			list := ui.List(c, &s.gtdList, len(s.gtdItems), func(i int) {
				if i < len(s.gtdItems) {
					// The virtualizer measures each item rounded
					// (Math.round of its border box) and stacks them at
					// those integer offsets.
					it := &s.gtdItems[i]
					h := sbGtdItemH(it)
					if it.kind == sbGKRow && it.ti < len(a.threads) && a.sbExtraOf(a.threads[it.ti].ID).partner != "" {
						h = 44 // the split partner line under the title
					}
					ui.Column(c.Key(it.key)).Height(h).Shrink(0).Children(func() {
						a.sbGtdItemView(c, p, it)
					})
				}
			}).Grow(1).TrackScroll(&s.mo.gtdScroll)
			s.glideIn = nil
			g.end(list)
			a.sbGtdSticky(c, p)
		})
		if area.RightClicked() && s.menu == menuBefore && s.gtdMenu == gtdBefore {
			b := area.Bounds()
			x, y, _ := area.PointerPosition()
			s.gtdMenu = &sbGtdMenuState{x: b.X + x, y: b.Y + y}
		}
		switch {
		case a.selectMode && len(a.sbSelectedIDs()) > 0:
			a.sbGtdBatchBar(c, p)
		case !a.selectMode:
			a.sbFooterPad(c, p, ui.Color{}, 6.5, 6.5, 6.5, 6.5)
		}
		a.sbResizeHandle(c, p)
	})
}

// sbSelectedIDs lists the picked threads in the list's order.
func (a *App) sbSelectedIDs() []string {
	var out []string
	seen := map[string]bool{}
	for _, ti := range a.sb.gtdFlat {
		if ti < len(a.threads) {
			id := a.threads[ti].ID
			if a.selected[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	for id, v := range a.selected {
		if v && !seen[id] {
			out = append(out, id)
		}
	}
	return out
}

// sbGtdSelectHeader is the selection header: N selected, Select All /
// Deselect All, and X.
func (a *App) sbGtdSelectHeader(c *ui.Context, p *theme.Palette) {
	n := len(a.sbSelectedIDs())
	all := n == len(a.sb.gtdFlat)
	ui.Row(c.Key("sbGtdSelHdr")).Shrink(0).Padding(6.5, 9.75).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Background(p.Muted.Alpha(0.5)).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("sidebar.gtd.selected", "{{count}} selected", "count", n)).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground).NoWrap()
			label := i18n.T("sidebar.gtd.selectAll", "Select All")
			if all {
				label = i18n.T("sidebar.gtd.deselectAll", "Deselect All")
			}
			b := ui.ButtonBase(c.Key("sbGtdAll")).Label(label)
			hov := b.Hovered()
			b.Children(func() {
				t := ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.Primary).NoWrap()
				if hov {
					t.Underline()
				}
			})
			if b.Clicked() {
				if all {
					a.selected = map[string]bool{}
				} else {
					for _, ti := range a.sb.gtdFlat {
						a.selected[a.threads[ti].ID] = true
					}
				}
			}
		})
		ui.Spacer(c)
		x := ghostIcon{w: 19.5, radius: radiusXl, icon: 14, fg: p.Foreground}.build(c, p, sbIX, i18n.T("common.cancel", "Cancel"))
		if x.Clicked() {
			a.selectMode, a.selected = false, map[string]bool{}
		}
	})
}

// sbGtdBatchBar is the outline Batch Actions button over the selection.
func (a *App) sbGtdBatchBar(c *ui.Context, p *theme.Palette) {
	ui.Box(c.Key("sbGtdBatch")).Shrink(0).Padding(6.5).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Background(p.Muted.Alpha(0.5)).Children(func() {
		label := i18n.T("sidebar.gtd.batchActions", "Batch Actions")
		b := ui.ButtonBase(c.Key("btn")).MinHeight(26).Radius(radiusXl).Padding(3.9, 9.75).Gap(6.5).Justify(ui.Center).AlignItems(ui.Center).Label(label).
			Border(1, p.Border)
		bg := ui.Color{}
		if p.Dark {
			bg = p.Input.Alpha(0.3)
			if b.Hovered() {
				bg = p.Input.Alpha(0.5)
			}
			b.Border(1, p.Input)
		} else if b.Hovered() {
			bg = hoverFill(p)
		}
		b.Background(bg).Transition(colorFade(hoverDuration))
		b.Children(func() {
			ui.Icon(c, luEllipsis).Size(14, 14).TextColor(p.Foreground).Shrink(0)
			ui.Text(c, label).FontSize(textSm).LineHeight(lhSm).FontWeight(500).TextColor(p.Foreground).NoWrap()
		})
		// A ContextMenuTrigger: only a right-click (or Ctrl-click) opens it.
		if b.RightClicked() && len(a.sbSelectedIDs()) > 0 {
			bb := b.Bounds()
			x, y, _ := b.PointerPosition()
			a.sb.menu = &sbMenuState{threadID: a.sbSelectedIDs()[0], x: bb.X + x, y: bb.Y + y, footer: true}
			a.sb.subOpen = ""
		}
	})
}

// sbGtdItemH is an item's rounded height: a row's 29.25 button, a
// section label's py-1 + 14.3, a header's py-1.5 + its 14px
// icon, or + text-xs's 13 line beside a label's dot; Show more's.
func sbGtdItemH(it *sbGtdItem) float32 {
	switch it.kind {
	case sbGKSection:
		return 21
	case sbGKHeader:
		if it.color != "" {
			return 23
		}
		return 24
	case sbGKRow:
		return 29
	}
	return 22
}

func (a *App) sbGtdItemView(c *ui.Context, p *theme.Palette, it *sbGtdItem) {
	switch it.kind {
	case sbGKSection:
		box := ui.Box(c.Key(it.key)).Padding(3.25, 9.75)
		box.Children(func() {
			sbSectionTitle(c, p, it.title) // Magpie's .nav-gl
		})
		if it.sec == "labels" && box.RightClicked() {
			b := box.Bounds()
			x, y, _ := box.PointerPosition()
			a.sb.gtdMenu = &sbGtdMenuState{x: b.X + x, y: b.Y + y}
		}
	case sbGKHeader:
		a.sbGtdHeader(c, p, it)
	case sbGKRow:
		if it.ti < len(a.threads) {
			a.sbGtdRow(c, p, it, &a.threads[it.ti])
		}
	case sbGKMore:
		label := i18n.T("sidebar.gtd.showMore", "Show {{count}} more", "count", it.more)
		if it.exp {
			label = i18n.T("sidebar.gtd.showLess", "Show less")
		}
		b := ui.ButtonBase(c.Key(it.key)).Padding(4.875, 13).Justify(ui.Center).AlignItems(ui.Center).Label(label)
		fg := p.MutedForeground
		if b.Hovered() {
			fg = p.Foreground
		}
		fg = fadeColor(b, fgKey{}, fg, hoverDuration)
		b.Children(func() {
			ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(fg).NoWrap()
		})
		if b.Clicked() {
			a.sb.gtdMore[it.sec] = !it.exp
			a.sb.gtdRev++
		}
	}
}

// sbGtdHeader is a collapsible header: chevron, the icon or a label's
// dot, the title and the count; muted, foreground on hover.
func (a *App) sbGtdHeader(c *ui.Context, p *theme.Palette, it *sbGtdItem) {
	// Magpie's side-nav row: --fg-2, --pill and --fg under the pointer;
	// the 6.5 margin keeps the words where the old full-bleed row had them.
	b := ui.ButtonBase(c.Key(it.key)).Margin(0, 6.5).Padding(4.875, 3.25).Radius(mgRowRadius).Gap(6.5).AlignItems(ui.Center).Label(it.title)
	if it.color == "" {
		b.Padding(4.375, 3.25, 5.375, 3.25) // the 24-DIP slot centres 0.5 higher
	}
	fg := p.SidebarForeground
	if b.Hovered() {
		fg = p.Foreground
		b.Background(sbHoverFill(p))
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() {
		ch := sbIChevronRight
		if it.open {
			ch = sbIChevronDown
		}
		ui.Icon(c, ch).Size(12, 12).TextColor(p.MutedForeground).Shrink(0)
		switch {
		case it.color != "":
			ui.Box(c).Size(9.75, 9.75).Radius(4.875).Background(ui.Hex(it.color)).Shrink(0)
		case it.amber:
			ui.Icon(c, it.icon).Size(14, 14).TextColor(sbAmber.Alpha(0.5)).Shrink(0)
		default:
			ui.Icon(c, it.icon).Size(14, 14).TextColor(p.MutedForeground).Shrink(0)
		}
		ui.Text(c, it.title).Grow(1).TextAlign(ui.Start).MaxLines(1).Ellipsis("…").FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg)
		ui.Text(c, strconv.Itoa(it.count)).FontSize(10).LineHeight(1.3).FontFeatures("tnum").TextColor(p.MutedForeground).NoWrap()
	})
	if b.Clicked() {
		a.sbGtdToggle(it.sec)
	}
	if strings.HasPrefix(it.sec, "label-") && b.RightClicked() {
		bb := b.Bounds()
		x, y, _ := b.PointerPosition()
		a.sb.gtdMenu = &sbGtdMenuState{labelID: it.sec[len("label-"):], x: bb.X + x, y: bb.Y + y}
	}
}

// sbGtdRow is ThreadItem: a full-width ghost row inside px-2; bg-muted
// when active, bg-primary/20 when picked; the star, the auto-todo mark,
// the title, and the working spinner or the unread dot at right-3.
func (a *App) sbGtdRow(c *ui.Context, p *theme.Palette, it *sbGtdItem, t *api.Thread) {
	id := t.ID
	title := sbTitle(t)
	sel := a.selectMode
	on := sel && a.selected[id]
	renaming := a.renaming == id && !sel
	active := a.current == id && !sel
	menuOpen := a.sb.menu != nil && a.sb.menu.threadID == id && (a.sb.menu.inst == nil || a.sb.menu.inst == it.key)
	ui.Box(c.Key(it.key)).PaddingX(6.5).Children(func() {
		row := ui.ButtonBase(c.Key("row")).MinHeight(29.25).Radius(mgRowRadius).Padding(5.2, 11.7, 5.2, 11.7).Gap(6.5) // m3: py-2 is 5.2 both sides (ref text y 111.3 in a 103.8 row)
		row.AlignItems(ui.Center).Label(title)
		if !renaming && !sel {
			a.w8ThreadDrag(row, id, title) // w8_dnd.go: threadDragProps
		}
		hovered := row.Hovered()
		if a.sb.mo.hl == id {
			row.Shadow(0, 0, 0, 2, p.Primary.Alpha(0.5)) // ring-2 ring-primary/50
		}
		glide, under := a.sbGlideRow(row, active && !on)
		switch {
		case on:
			row.Background(p.Primary.Alpha(0.2))
		case under: // the list's sliding selection (mg_glide.go)
		case active && !glide: // Magpie: the open one lifted white on its ring
			sbOnLook(row, p)
		case active:
		case hovered || menuOpen:
			row.Background(sbHoverFill(p))
		}
		row.Transition(colorFade(hoverDuration))
		tfg := p.SidebarForeground
		if active {
			tfg = p.Foreground
		}
		row.Children(func() {
			switch {
			case sel && on:
				ui.Icon(c, luSquareCheckBig).Size(13, 13).TextColor(p.Primary).Shrink(0)
			case sel:
				ui.Icon(c, sbISquare).Size(13, 13).TextColor(p.MutedForeground).Shrink(0)
			case t.IsFavorited:
				ui.Icon(c, sbIStarFill).Size(13, 13).TextColor(sbAmber.Alpha(0.5)).Shrink(0) // the Button's [&_svg]:size-4
			}
			m := sbThreadMeta(t)
			if !sel && m.AutoTodo != nil && m.GtdStatus == "todo" {
				ui.Box(c.Key("auto")).Shrink(0).Tooltip(i18n.T("sidebar.gtd.autoTagged", "Tagged by Alma") + ": " + m.AutoTodo.What).Children(func() {
					ui.Icon(c, sbIListTodo).Size(13, 13).TextColor(p.Primary.Alpha(0.5))
				})
			}
			if renaming {
				a.sbRenameInput(c, p, id, title, p.Foreground)
			} else {
				a.gwcRedact(ui.Text(c, title).Grow(1).MinWidth(0).TextAlign(ui.Start).MaxLines(1).Ellipsis("…").
					FontSize(textSm).LineHeight(lhSm).FontWeight(sbRowWeight(active)).TextColor(tfg), tfg, gwcBar)
				if tag, ok := a.sbProjectTag(c, p, t); ok && (a.generating[id] || a.unread[id]) {
					tag.MarginEnd(9.75) // clear of the spinner/dot at right-3
				}
				a.sbDraftPen(c, p, id, 12)
			}
		})
		switch {
		case a.generating[id]:
			ui.Row(c).Absolute().Right(9.75).Top(0).Bottom(0).AlignItems(ui.Center).PassThrough().Children(func() {
				p3ClockSpinner(c).FontSize(textXs).LineHeight(lhXs)
			})
		case a.unread[id]:
			ui.Row(c).Absolute().Right(9.75).Top(0).Bottom(0).AlignItems(ui.Center).PassThrough().Children(func() {
				ui.Box(c).Size(4.875, 4.875).Radius(2.4375).Background(a.ux26DotColor(p, id))
			})
		}
		if renaming {
			return
		}
		if row.RightClicked() {
			b := row.Bounds()
			x, y, _ := row.PointerPosition()
			a.sbOpenMenu(id, b.X+x, b.Y+y)
			if a.sb.menu != nil {
				a.sb.menu.inst = it.key
			}
		}
		slid := a.ux21Shifted(c, row, &a.sb.gtdList, fmt.Sprint(it.key)) // ux21_shift.go
		if row.Clicked() && !slid {
			if sel {
				s := &a.sb
				if c.Modifiers()&ui.Shift != 0 && s.lastSel >= 0 {
					lo, hi := min(s.lastSel, it.flat), max(s.lastSel, it.flat)
					for k := lo; k <= hi && k < len(s.gtdFlat); k++ {
						a.selected[a.threads[s.gtdFlat[k]].ID] = true
					}
				} else if on {
					delete(a.selected, id)
				} else {
					a.selected[id] = true
				}
				s.lastSel = it.flat
			} else if a.current != id {
				a.ux21OpenRow(id)
			}
		}
		if !sel && !slid && row.DoubleClicked() {
			a.renaming, a.renameText = id, title
		}
	})
}

// sbSetStatus moves threads to a status; from the batch menu it also
// leaves Select Mode.
func (a *App) sbSetStatus(ids []string, status string) {
	for _, id := range ids {
		a.sbPatchMeta(id, map[string]any{"gtdStatus": status})
	}
	if len(ids) > 1 || (a.selectMode && len(ids) == 1 && a.selected[ids[0]]) {
		a.selectMode, a.selected = false, map[string]bool{}
	}
}

// sbToggleLabel toggles a label on each thread on its own.
func (a *App) sbToggleLabel(ids []string, labelID string) {
	for _, id := range ids {
		t := a.threadByID(id)
		if t == nil {
			continue
		}
		cur := sbThreadMeta(t).LabelIDs
		next := make([]string, 0, len(cur)+1)
		had := false
		for _, l := range cur {
			if l == labelID {
				had = true
				continue
			}
			next = append(next, l)
		}
		if !had {
			next = append(next, labelID)
		}
		a.sbPatchMeta(id, map[string]any{"labelIds": next})
	}
}

// sbLabelItem is a label menu item: the color dot and the name.
func (a *App) sbLabelItem(c *ui.Context, p *theme.Palette, lb api.UISThreadLabel, trailing func()) ui.Element {
	b := ui.ButtonBase(c.Key(lb.ID)).MinHeight(26).Radius(radiusSm).Padding(4.875, 6.5).Gap(6.5).AlignItems(ui.Center).Label(lb.Name).Margin(0, 0, 1.625, 0).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(p.Muted)
	}
	return b.Children(func() {
		ui.Box(c).Size(9.75, 9.75).Radius(4.875).Background(ui.Hex(lb.Color)).Shrink(0)
		ui.Text(c, lb.Name).Grow(1).TextAlign(ui.Start).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).NoWrap()
		if trailing != nil {
			trailing()
		}
	})
}

// sbBatchMenuItems is the menu over a picked row (or Batch Actions):
// Move to Status, Toggle Label, summarize, Delete Selected.
func (a *App) sbBatchMenuItems(c *ui.Context, p *theme.Palette, item func(key string, icon *ui.SVG, iconFg ui.Color, label string, fg ui.Color) bool, sub func(key string, icon *ui.SVG, label string), close func()) {
	s := &a.sb
	sub("bstatus", sbIListTodo, i18n.T("sidebar.gtd.moveToStatus", "Move to Status"))
	if len(s.lp.labels.list) > 0 {
		sub("blabels", sbITag, i18n.T("sidebar.gtd.toggleLabel", "Toggle Label"))
	}
	if len(a.mvProjects()) > 0 || a.mvAnyInProject(a.sbSelectedIDs()) {
		sub("bmove", luFolderInput, mvLabel()) // sidebar_move.go
	}
	if ids := a.sbSelectedIDs(); len(ids) > 0 {
		if item("bfav", luStar, p.Foreground, sbSelFavLabel(a.sbAllFavorited(ids)), p.Foreground) {
			a.sbFavoriteSelected(ids)
			close()
		}
		on := a.ux36AllUnread(ids)
		if item("bunread", luMailDot, p.Foreground, ux36Label(on, len(ids)), p.Foreground) { // ux36_mark_unread.go
			a.ux36SetUnread(ids, !on)
			close()
		}
	}
	menuSeparator(c, p)
	if !s.menuShown.footer {
		if item("bsumm", sbICompass, p.Foreground, i18n.T("sidebar.gtd.summarizeSelected", "Have Alma read the selected"), p.Foreground) {
			a.sbSummarize(a.sbSelectedIDs())
			close()
		}
		menuSeparator(c, p)
	}
	label := i18n.T("sidebar.gtd.deleteSelected", "Delete Selected", "count", len(a.sbSelectedIDs()))
	if sbMenuItem(c, p, "bdel", luTrash2, p.Destructive, label, p.Destructive, nil).Margin(0).Clicked() && s.menu != nil {
		s.batch = true
		close()
	}
}

// sbGtdMenu is a label header's menu (Rename, Delete) or the Labels
// section's (Add Label).
func (a *App) sbGtdMenu(c *ui.Context, p *theme.Palette) {
	s := &a.sb
	open := s.gtdMenu != nil
	if open {
		s.gtdMenuLast = *s.gtdMenu
	}
	if !s.gtdMenuPres.shown(open) {
		return
	}
	m := s.gtdMenuLast
	const w = 156
	ui.Overlay(c, func() {
		panel := menuPanel(ui.Column(c.Key("sb-gtd-menu")), p, w)
		x, y, dx := mrCtxPosC(c, m.x, m.y, w, panel.LayoutBounds().H) // mr_ctxmenu.go: Radix flip
		panel.Absolute().Left(x).Top(y)
		s.gtdMenuPres.radix(panel, open, dx, 0, .5, .5)
		panel.Children(func() {
			l := &s.lp.labels
			if m.labelID == "" {
				if sbMenuItem(c, p, "add", sbITag, p.Foreground, i18n.T("sidebar.gtd.addLabel", "Add Label"), p.Foreground, nil).Margin(0).Clicked() && open {
					a.uiSOpenLabelDialog(l, nil)
					s.gtdMenu = nil
				}
				return
			}
			var lb *api.UISThreadLabel
			for i := range l.list {
				if l.list[i].ID == m.labelID {
					cp := l.list[i]
					lb = &cp
				}
			}
			if lb == nil {
				s.gtdMenu = nil
				return
			}
			if sbMenuItem(c, p, "ren", luPencil, p.Foreground, i18n.T("sidebar.gtd.renameLabel", "Rename Label"), p.Foreground, nil).Clicked() && open {
				a.uiSOpenLabelDialog(l, lb)
				s.gtdMenu = nil
			}
			menuSeparator(c, p)
			if sbMenuItem(c, p, "del", luTrash2, p.Destructive, i18n.T("sidebar.gtd.deleteLabel", "Delete Label"), p.Destructive, nil).Margin(0).Clicked() && open {
				l.del, l.delShow = lb, true
				fa1GTDLabelDel(l, lb) // fa1_gtdlabel.go: the sidebar.gtd wording
				s.gtdMenu = nil
			}
		})
		if open && (panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape)) {
			s.gtdMenu = nil
		}
	})
}
