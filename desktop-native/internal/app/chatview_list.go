package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The message list's overlays: the scroll-to-bottom button and the
// conversation timeline (ChatLayout / ConversationTimeline).

const (
	cvBtnSize     = 32.5 // w-10 h-10
	cvBtnBottom   = 26   // bottom: inputHeight + 26
	cvBtnDur      = 200 * time.Millisecond
	cvTlMinW      = 10
	cvTlMaxW      = 22
	cvTlSpacing   = 7
	cvTlDense     = 4
	cvTlMaxH      = 320
	cvTlTrackW    = 26 // w-8
	cvTlRight     = cgTlRight
	cvTlClose     = 140 * time.Millisecond // CLOSE_DELAY
	cvTlCardW     = 260                    // w-80
	cvTlPreview   = 400
	cvTlMinMsgs   = 5 // Chat.tsx shows the rail past five messages
	cvTlBarBottom = 256
)

type cvScaleKey struct{}

// cvScrollButtonInner is the floating "Follow bottom" button, shown while the
// list does not follow its end: a 40px frosted circle, hover:scale-110
// over 200ms, ArrowDown (or the loading orb while generating).
func (a *App) cvScrollButtonInner(c *ui.Context, p *theme.Palette, ts *threadState) {
	label := i18n.T("chat.followBottom", "Follow bottom")
	b := ui.ButtonBase(c.Key("cv-scroll-bottom")).Size(cvBtnSize, cvBtnSize).Radius(cvBtnSize / 2).Label(label).Tooltip(label).Justify(ui.Center).AlignItems(ui.Center)
	hovered := b.Hovered()
	fg := p.Foreground.Alpha(0.8)
	border := p.Border.Alpha(0.6)
	tint := p.Background.Alpha(0.7)
	if p.Dark {
		fg = ui.RGBA(255, 255, 255, 0.8)
		border = ui.RGBA(255, 255, 255, 0.1)
		tint = p.Background.Alpha(0.3)
	}
	if hovered {
		fg = p.Foreground
	}
	frost(b, true, 16, tint)
	b.Border(1, border).Shadow(0, 25, 50, -12, ui.RGBA(0, 0, 0, 0.25))
	sc := float32(1)
	if hovered {
		sc = 1.1
	}
	if sc = fadeValue(b, cvScaleKey{}, sc, cvBtnDur); sc != 1 {
		b.TransformOrigin(0.5, 0.5).Scale(sc, sc)
	}
	b.Children(func() {
		if a.generating[ts.id] {
			// LoadingOrb: the native spinner stands in for the orb.
			ui.Spinner(c).FontSize(textBody).TextColor(fg)
		} else {
			ui.Icon(c, cviArrowDown).Size(iconSize, iconSize).TextColor(fg)
		}
	})
	if b.Clicked() {
		ts.list.FollowEnd = true
		ts.list.ScrollToEnd()
	}
}

// cvScrollButton places the button: left-1/2 -translate-x-1/2, bottom
// inputHeight + 26 (the list pane ends at the composer).
func (a *App) cvScrollButton(c *ui.Context, p *theme.Palette, ts *threadState) {
	if ts.data == nil || len(ts.data.Messages) == 0 || ts.list.AtEnd() {
		return
	}
	ui.Row(c.Key("cv-scroll-row")).Absolute().Left(0).Right(0).Bottom(cvBtnBottom).Justify(ui.Center).PassThrough().Children(func() {
		a.cvScrollButtonInner(c, p, ts)
	})
}

// ---- conversation timeline ----

type cvTurn struct {
	msg    int // index of the turn's first message
	title  string
	body   string
	length int
	width  float32
}

type cvTimeline struct {
	thread  string
	n       int
	lastID  string
	gen     bool
	turns   []cvTurn
	ofMsg   []int // message index -> turn index
	hovered bool
	pointer int
	leftAt  time.Time
}

type cvTlKey struct{ i int }

// cvTurns groups the messages into prompt -> response turns, recomputed
// only when the list changes shape (not per frame).
func (a *App) cvTurns(ts *threadState) []cvTurn {
	tl := &a.cv.tl
	msgs := ts.data.Messages
	lastID := ""
	if len(msgs) > 0 {
		lastID = msgs[len(msgs)-1].ID
	}
	gen := a.generating[ts.id]
	if tl.thread == ts.id && tl.n == len(msgs) && tl.lastID == lastID && tl.gen == gen && tl.turns != nil {
		return tl.turns
	}
	tl.thread, tl.n, tl.lastID, tl.gen = ts.id, len(msgs), lastID, gen
	tl.turns = tl.turns[:0]
	tl.ofMsg = tl.ofMsg[:0]
	cur := -1
	for i := range msgs {
		m := &msgs[i]
		role := m.Role()
		if role != "user" && role != "assistant" {
			tl.ofMsg = append(tl.ofMsg, max(cur, 0))
			continue
		}
		text := strings.TrimSpace(messageText(m)) // raw: toPreview needs the line starts (rg_timeline.go)
		if role == "user" || cur < 0 {
			t := cvTurn{msg: i, length: len(text)}
			if role == "user" {
				t.title = text
			} else {
				t.body = text
			}
			tl.turns = append(tl.turns, t)
			cur = len(tl.turns) - 1
		} else {
			t := &tl.turns[cur]
			if t.body == "" {
				t.body = text
			} else if text != "" {
				t.body += " " + text
			}
			t.length += len(text)
		}
		tl.ofMsg = append(tl.ofMsg, cur)
	}
	minL, maxL := 0, 1
	for i, t := range tl.turns {
		if i == 0 || t.length < minL {
			minL = t.length
		}
		maxL = max(maxL, t.length)
	}
	for i := range tl.turns {
		t := &tl.turns[i]
		rgTlCardText(t) // rg_timeline.go: toPreview, capped
		if maxL == minL {
			t.width = (cvTlMinW + cvTlMaxW) / 2
			continue
		}
		r := float32(t.length-minL) / float32(maxL-minL)
		t.width = float32(int((cvTlMinW+r*(cvTlMaxW-cvTlMinW))*4+0.5)) / 4
	}
	return tl.turns
}

// cvTimeline is ConversationTimeline: one marker per turn on a rail at
// the pane's right, the current turn darker, a preview card on hover,
// click to scroll there.
func (a *App) cvTimelineView(c *ui.Context, p *theme.Palette, ts *threadState, pane ui.Element) {
	if ts.data == nil {
		return
	}
	msgs := ts.data.Messages
	ua := 0
	for i := range msgs {
		if r := msgs[i].Role(); r == "user" || r == "assistant" {
			ua++
			if ua > cvTlMinMsgs {
				break
			}
		}
	}
	if ua <= cvTlMinMsgs {
		return
	}
	turns := a.cvTurns(ts)
	if len(turns) == 0 {
		return
	}
	tl := &a.cv.tl
	pb := pane.Bounds()
	if pb.H <= 0 {
		c.After(0)
		return
	}
	// The current turn: the last at the end, the first at the top, else
	// the row a quarter of the way down the viewport.
	cur := len(turns) - 1
	if !ts.list.AtEnd() {
		first, last := ts.list.Visible()
		if last >= first {
			row := first + (last-first)/4
			if first == 0 && ts.list.Offset() <= 4 {
				row = 0
			}
			if row < len(tl.ofMsg) {
				cur = tl.ofMsg[row]
			}
		}
	}
	if r := a.czJumpPinned(ts); r >= 0 && r < len(tl.ofMsg) {
		cur = tl.ofMsg[r] // the jump's target while it glides (cz_jump.go)
	}
	// The band between the title bar and the composer; the bar's
	// measurement falls back to 256px in the Electron build too.
	_ = a.cvTlRail(c, p, cvTlSrc{
		id: ts.id, turns: turns, cur: cur, ts: ts,
		zoneStart: float32(cvTlBarBottom + 16), zoneEnd: pb.Y + pb.H - 12 - rgTlInputLead,
		scrollTo: func(i int) { a.cvScrollToTurn(ts, i) },
	}, pane)
}

// cvTlSrc is what the rail shows: an Alma thread's turns, or an agent's
// chat's (hdc_timeline.go; ts nil: no multi-select, no file chips).
type cvTlSrc struct {
	id        string
	turns     []cvTurn
	cur       int
	ts        *threadState
	zoneStart float32 // the band it may take, on screen
	zoneEnd   float32
	scrollTo  func(i int)
}

// cvTlRail draws the rail for src in pane, centred on its band; nothing
// (false) when the band is too short for it.
func (a *App) cvTlRail(c *ui.Context, p *theme.Palette, src cvTlSrc, pane ui.Element) bool {
	tl := &a.cv.tl
	ts, turns, cur := src.ts, src.turns, src.cur
	pb := pane.Bounds()
	if len(turns) == 0 {
		return false
	}
	if pb.H <= 0 {
		c.After(0)
		return false
	}
	zoneStart, zoneEnd := src.zoneStart, src.zoneEnd
	room := zoneEnd - zoneStart
	trackCap := max(0, min(cvTlMaxH, room-2*8-8))
	spacing := float32(cvTlSpacing)
	total := float32(len(turns)-1) * spacing
	scrollable := false
	if total > trackCap {
		if s := trackCap / float32(len(turns)-1); s >= cvTlDense {
			spacing, total = s, trackCap
		} else {
			// Dense: the track scrolls (w5_timeline.go: wheel at 0.5×, held
			// while hovered; otherwise it follows the current turn).
			spacing, total, scrollable = cvTlDense, trackCap, true
		}
	}
	trackH := total + 8
	if trackH+16 > room {
		return false
	}
	center := float32(int((zoneStart+zoneEnd)/2+0.5)) - pb.Y
	maxScroll := float32(0)
	if scrollable {
		maxScroll = float32(len(turns)-1)*spacing - total
	}
	scroll := a.w5TlScroll(src.id, cur, spacing, total, maxScroll) // w5_timeline.go: held while hovered, wheel

	track := ui.Box(c.Key("cv-timeline")).Absolute().Right(cvTlRight).Top(center-trackH/2).Size(cvTlTrackW, trackH).Cursor(ui.CursorPointer)
	a.w5TlWheel(track, maxScroll) // w5_timeline.go
	hov := track.Hovered()
	pointer := -1
	if hov {
		if _, y, ok := track.PointerPosition(); ok {
			pointer = max(0, min(len(turns)-1, int((y-4+scroll)/spacing+0.5)))
			tl.pointer = pointer
		}
	}
	// CLOSE_DELAY: leaving keeps the card for 140ms (crossing to it).
	now := c.Now()
	switch {
	case hov:
		tl.hovered, tl.leftAt = true, time.Time{}
	case tl.hovered:
		if tl.leftAt.IsZero() {
			tl.leftAt = now
		}
		if d := now.Sub(tl.leftAt); d >= cvTlClose {
			tl.hovered = false
		} else {
			c.After(cvTlClose - d)
		}
	}
	a.c4TimelineHaptic(pointer, tl.hovered, len(turns), now) // c4_haptics.go: rail detents
	active := -1
	if tl.hovered {
		active = max(0, min(len(turns)-1, tl.pointer))
	}
	if track.Clicked() && pointer >= 0 {
		src.scrollTo(pointer)
	}
	track.Children(func() {
		lo := max(0, int((scroll-4)/spacing))
		hi := min(len(turns)-1, int((scroll+trackH+4)/spacing)+1)
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Clip().PassThrough().Children(func() {
			for i := lo; i <= hi; i++ {
				y := float32(i)*spacing + 4 - scroll
				w := turns[i].width
				h := float32(1.5)
				col := p.MutedForeground.Alpha(0.3)
				switch {
				case i == active || i == pointer:
					h, col = 2, p.Foreground
				case i == cur:
					h, col = 2, p.Foreground.Alpha(0.7)
				default:
					w *= 0.55
				}
				if ts != nil && a.polTlSelected(ts, turns, i) {
					h, col = 2.5, p.Primary
				}
				m := ui.Box(c.Key(cvTlKey{i})).Absolute().Right(0).Top(y - h/2).Height(h).Radius(1).PassThrough()
				m.Opacity(w5TlFade(y, trackH, scroll, maxScroll)) // w5_timeline.go: the scrolled ends' mask
				w = m.AnimateWith(cvTlKey{}, w, hoverDuration, twEaseOut)
				m.Width(w).Background(m.AnimateColor(fgKey{}, col, ui.Animation{Duration: hoverDuration, Ease: twEaseOut}))
			}
		})
		if active >= 0 {
			a.cvTimelineCard(c, p, src, active, float32(active)*spacing+4-scroll, trackH)
		}
	})
	if ts != nil {
		a.polTlBar(c, p, ts, turns, center+trackH/2)
	}
	return true
}

// cvTimelineCard is the hover preview: w-80 rounded-2xl border bg-popover
// p-3.5 shadow-xl, the prompt (2 lines) over the reply (3 lines).
func (a *App) cvTimelineCard(c *ui.Context, p *theme.Palette, src cvTlSrc, i int, y, trackH float32) {
	ts, turns := src.ts, src.turns
	t := &turns[i]
	wrap := ui.Box(c.Key("cv-tl-card")).Absolute().Right(cvTlTrackW).PaddingEnd(6.5)
	h := wrap.Bounds().H
	if h <= 0 {
		h = 96
		c.After(0)
	}
	y = min(max(4, min(trackH-4, y)), trackH-h/2)
	wrap.Top(y - h/2)
	if wrap.Hovered() {
		a.cv.tl.leftAt = time.Time{}
		a.cv.tl.hovered = true
	}
	selClick := false
	var card ui.Element
	wrap.Children(func() {
		// Built inside wrap, so wrap lays it out (pol_timeline.go).
		card = ui.Column(c).Width(cvTlCardW).Padding(11.375).Radius(13).Background(p.Popover).Border(1, p.Border.Alpha(0.7)).
			Shadow(0, 20, 25, -5, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 8, 10, -6, ui.RGBA(0, 0, 0, 0.1)).Clip().Cursor(ui.CursorPointer)
		card.Children(func() {
			if ts != nil {
				selClick = a.polTlSelectBtn(c, p, ts, turns, i)
			}
			ui.Text(c, t.title).FontSize(textBody).LineHeight(1.375).FontWeight(600).TextColor(p.Foreground).MaxLines(2).Ellipsis("…").PaddingEnd(19.5)
			if t.body != "" {
				ui.Text(c, t.body).FontSize(textXs).LineHeight(1.625).TextColor(p.MutedForeground).MaxLines(3).Ellipsis("…").Margin(4.875, 0, 0, 0)
			}
			if ts != nil {
				a.w5TlChips(c, p, ts, turns, i) // w5_timeline.go
			}
		})
	})
	if card.Clicked() && !selClick {
		src.scrollTo(i)
	}
}

// cvScrollToTurn is scrollToMessage: the turn's prompt at the top, and the
// list stops following the bottom.
func (a *App) cvScrollToTurn(ts *threadState, i int) {
	turns := a.cv.tl.turns
	if i < 0 || i >= len(turns) {
		return
	}
	a.czScrollToRow(ts, turns[i].msg) // behavior 'smooth' (cz_jump.go)
}
