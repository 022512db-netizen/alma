package app

// The screen's terminal manners: characters on a grid of cells (a wide
// CJK character or an emoji takes two, so the columns of a TUI line up as
// in the terminal), double-click selecting a word as Chromium does on
// origin's web-text screen and triple-click a line, and an overlay scroll bar, the
// thumb of the app's scroll containers with index.css's hover and active
// colors, which a drag scrolls.

import (
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// MARK: - Cells

// hdtGridSpan puts a shaped span's characters on the cell grid from x0:
// each grapheme at its column, centered in its one or two cells, and
// returns where each rune starts and the span's width. g's X becomes the
// row's.
func hdtGridSpan(text string, g []ui.Glyph, x0, cellW float32) (xs []float32, w float32) {
	nr := utf8.RuneCountInString(text)
	start := make([]float32, nr+1)
	for i := range start {
		start[i] = -1
	}
	end := float32(0)
	for i := range g {
		if c := g[i].Cluster; c >= 0 && c < nr && (start[c] < 0 || g[i].X < start[c]) {
			start[c] = g[i].X
		}
		end = max(end, g[i].X+g[i].Advance)
	}
	start[nr] = end
	for i := nr - 1; i >= 0; i-- {
		if start[i] < 0 {
			start[i] = start[i+1]
		}
	}
	shift := make([]float32, nr)
	xs = make([]float32, nr)
	col, ri := 0, 0
	for _, gs := range herdr.Graphemes(text) {
		n := utf8.RuneCountInString(gs)
		cw := float32(herdr.CellWidth(gs)) * cellW
		at := float32(col) * cellW
		adv := start[min(ri+n, nr)] - start[ri]
		if adv <= 0 {
			adv = cw
		}
		d := at + (cw-adv)/2 - start[ri]
		for k := ri; k < ri+n && k < nr; k++ {
			shift[k], xs[k] = d, x0+at
		}
		col += herdr.CellWidth(gs)
		ri += n
	}
	for i := range g {
		c := g[i].Cluster
		if c >= 0 && c < nr {
			g[i].X += shift[c]
		}
		g[i].X += x0
	}
	return xs, float32(col) * cellW
}

// MARK: - Words and lines

// hdtWordAt is the word around rune i of t, as a double click on
// origin's web-text screen takes it.
func hdtWordAt(t []rune, i int) (from, to int) {
	return z6wWordAt(t, i) // z6w_words.go: Chromium's words, as origin's web-text screen
}

// under is the rune under x, which a double click takes the word of.
func (rw *hdtRow) under(x float32) int {
	for i := 0; i < len(rw.text); i++ {
		if x < rw.xs[i+1] {
			return i
		}
	}
	return len(rw.text)
}

// hdtSelMode is how a drag extends a selection: by runes, by the words
// of a double click, or by the lines of a triple click.
type hdtSelMode int

const (
	hdtSelRunes hdtSelMode = iota
	hdtSelWords
	hdtSelLines
)

// hdtLess orders two [row, rune] places.
func hdtLess(a, b [2]int) bool { return a[0] < b[0] || a[0] == b[0] && a[1] < b[1] }

// selSpan is the word or line around [row, rune] at, in mode.
func (st *hdtScreenState) selSpan(at [2]int, mode hdtSelMode) (from, to [2]int) {
	if at[0] < 0 || at[0] >= len(st.rows) {
		return at, at
	}
	t := st.rows[at[0]].text
	if mode == hdtSelLines {
		if at[0]+1 < len(st.rows) { // z6: a triple click takes the line break too, as in Chromium
			return [2]int{at[0], 0}, [2]int{at[0] + 1, 0}
		}
		return [2]int{at[0], 0}, [2]int{at[0], len(t)}
	}
	f, e := hdtWordAt(t, at[1])
	return [2]int{at[0], f}, [2]int{at[0], e}
}

// selectAt starts a selection at a press of clicks clicks, at x, y.
func (st *hdtScreenState) selectAt(x, y float32, clicks int) {
	at := st.pos(x, y)
	st.selMode = hdtSelRunes
	switch {
	case clicks >= 3:
		st.selMode = hdtSelLines
	case clicks == 2:
		st.selMode = hdtSelWords
		at = st.under(x, y)
	}
	if st.selMode == hdtSelRunes {
		st.sel = hdtSel{on: true, dragging: true, a: at, b: at}
		return
	}
	st.selFrom, st.selTo = st.selSpan(at, st.selMode)
	if st.selMode == hdtSelWords {
		st.selFrom, st.selTo = st.z6wDoubleClick(x, y) // z6w: caret side, dictionary, emoji
	}
	st.sel = hdtSel{on: true, dragging: true, a: st.selFrom, b: st.selTo}
}

// selectTo extends the selection to x, y, by its mode's units.
func (st *hdtScreenState) selectTo(x, y float32) {
	if st.selMode == hdtSelRunes {
		st.sel.b = st.pos(x, y)
		return
	}
	at := st.pos(x, y)
	if st.selMode == hdtSelWords {
		at = st.under(x, y)
	}
	from, to := st.selSpan(at, st.selMode)
	if hdtLess(from, st.selFrom) {
		st.sel.a, st.sel.b = st.selTo, from
	} else {
		st.sel.a, st.sel.b = st.selFrom, hdtMaxAt(to, st.selTo)
	}
}

func hdtMaxAt(a, b [2]int) [2]int {
	if hdtLess(a, b) {
		return b
	}
	return a
}

// under is the row and rune under a point of the element.
func (st *hdtScreenState) under(x, y float32) [2]int {
	at := st.pos(x, y)
	if at[0] >= 0 && at[0] < len(st.rows) {
		at[1] = st.rows[at[0]].under(x + st.scrollX - hdtPadX)
	}
	return at
}

// MARK: - The scroll bar

// The screen scrolls in a plain overflow-y-auto box, so its bar is the
// page's: index.css sets `* { scrollbar-width: thin; scrollbar-color }`,
// and since Chromium 121 those standard properties win over the
// ::-webkit-scrollbar rules beside them (8px track, 4px thumb), so on
// macOS the bar is Chromium's thin overlay bar (measured in Chromium 151
// at 2x): a 6px pill 1px off the right edge, 9px and 2px off while the
// pointer is on it, inset 2px from the ends of a thumb box that is the
// box's height × view/content (26px at least) travelling over height − 1;
// shown by a scroll, held 530ms, then faded over 200ms; never shown by
// hover alone, and one color throughout (scrollbar-color's thumb, 18% of
// the foreground; dark #f5f7fb at 35%).
const (
	hdtBarHold     = 530 * time.Millisecond
	hdtBarFade     = 200 * time.Millisecond
	hdtBarReach    = 11 // the expanded pill and its inset: the bar's hit zone
	hdtBarW        = 6
	hdtBarInset    = 1
	hdtBarWideW    = 9
	hdtBarWideIn   = 2
	hdtBarEnds     = 2  // the pill's inset from its thumb box's ends
	hdtBarMinThumb = 26 // the thumb box's least length
)

// hdtBar is the overlay bar's state.
type hdtBar struct {
	at       time.Time // the last scroll the user made
	hover    bool      // the pointer is on the bar's track while it shows
	dragging bool
	grab     float32   // where in the thumb the drag holds it
	z6WideAt time.Time // z6: when the pointer took the bar (z6WideW)
}

// hdtBarBox is the thumb box, start and length, of a bar along h for a
// view of view in content scrolled to off.
func hdtBarBox(h, view, content, off float32) (start, length float32) {
	if content <= view || h <= 0 {
		return 0, h
	}
	length = min(max(h*view/content, hdtBarMinThumb), h)
	travel := max(h-1-length, 0)
	return travel * hdtClamp(off/(content-view), 0, 1), length
}

// thumb returns the thumb box of the screen's bar in a box h tall.
func (st *hdtScreenState) thumb(h float32) (start, length float32) {
	return hdtBarBox(h, h, max(st.contentH, h), st.scrollY)
}

// barShows reports whether the bar shows at now: always while held or
// hovered; under ScrollbarsOnScroll for a while after a scroll, else
// while the pointer is over the screen.
func (st *hdtScreenState) barShows(now time.Time) bool {
	if st.maxY <= 0 {
		return false
	}
	if st.barS.dragging || st.barS.hover {
		return true
	}
	if !ui.ScrollbarsOnScroll {
		return true // z6: the classic bar is always on (z6_termbar.go)
	}
	return !st.barS.at.IsZero() && now.Sub(st.barS.at) < hdtBarHold+hdtBarFade
}

// onBar reports whether x is on the bar's track.
func (st *hdtScreenState) onBar(x float32) bool {
	return st.maxY > 0 && x >= st.viewW-hdtBarReach && x <= st.viewW
}

// hoverBar follows the pointer at x: it takes the bar only while the bar
// shows, and leaving it starts the hold over, as Chromium's overlay bar.
func (st *hdtScreenState) hoverBar(x float32) {
	if z6Classic() {
		return // z6: hover is the classic bar's own (z6cbPaint)
	}
	on := st.onBar(x) && (st.barS.hover || st.barShows(st.now))
	if st.barS.hover && !on && ui.ScrollbarsOnScroll {
		st.barS.at = st.now
	}
	if on && !st.barS.hover && !st.barS.dragging {
		st.barS.z6WideAt = st.now // z6: the widening's start
	}
	st.barS.hover = on
}

// barPress takes a press at x, y on the bar, where it shows: a press on
// the thumb drags it, one on the track pages toward it, as Chromium's.
func (st *hdtScreenState) barPress(x, y float32) bool {
	if z6Classic() || !st.onBar(x) || !st.barShows(st.now) {
		return false
	}
	s, l := st.thumb(st.viewH)
	switch {
	case y < s:
		st.scrollY = hdtClamp(st.scrollY-z6PageStep(st.viewH), 0, st.maxY) // z6: Chromium's page
		s, _ = st.thumb(st.viewH)
	case y > s+l:
		st.scrollY = hdtClamp(st.scrollY+z6PageStep(st.viewH), 0, st.maxY) // z6: Chromium's page
		s, _ = st.thumb(st.viewH)
	}
	st.scrolled()
	st.barS.dragging, st.barS.grab = true, y-s
	return true
}

// barDrag follows the thumb's drag to y.
func (st *hdtScreenState) barDrag(y float32) {
	if z6Classic() {
		st.z6cbDrag(y) // z6
		return
	}
	_, l := st.thumb(st.viewH)
	if travel := st.viewH - 1 - l; travel > 0 {
		st.scrollY = hdtClamp((y-st.barS.grab)/travel*st.maxY, 0, st.maxY)
	}
	st.scrolled()
}

// scrolled marks a scroll the user made, which shows the bar.
func (st *hdtScreenState) scrolled() {
	st.pinned = st.maxY-st.scrollY < hdtPinSlack
	st.historyAtEnd = st.history != nil && st.pinned // n3b: the user took the history to its bottom
	// ScreenView's onScroll loads the history at the top by any route
	// (the bar's drag and paging too); hdtScreen picks it up.
	st.topReached = st.scrollY <= 0 && st.maxY > 0
	st.barS.at = st.now
}

// hdtPaintBar paints the overlay bar while it shows (barShows), fading it
// out at the end of its hold.
func hdtPaintBar(pt *ui.Painter, p *theme.Palette, st *hdtScreenState, r ui.Rect) {
	if z6Classic() {
		z6cbPaint(pt, p, st, r) // z6
		return
	}
	now := pt.Now()
	if !st.barShows(now) {
		return
	}
	alpha := float32(1)
	if ui.ScrollbarsOnScroll && !st.barS.dragging && !st.barS.hover {
		since := now.Sub(st.barS.at)
		if since < hdtBarHold {
			pt.After(hdtBarHold - since)
		} else {
			pt.AnimationFrame()
			alpha = 1 - float32(since-hdtBarHold)/float32(hdtBarFade)
		}
	}
	s, l := st.thumb(r.H)
	w, in := float32(hdtBarW), float32(hdtBarInset)
	if st.barS.hover || st.barS.dragging {
		w, in = z6WideW(pt, st.barS.z6WideAt) // z6: AppKit's widening
	}
	thumb := ui.Rect{X: r.X + r.W - in - w, Y: r.Y + s + hdtBarEnds, W: w, H: l - 2*hdtBarEnds}
	pt.Fill(thumb, p.Scrollbar.Alpha(alpha), w/2)
}
