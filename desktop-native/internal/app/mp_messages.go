package app

// Motion parity (d4): the message list's entry and exit motion as
// index.css plays it: a sent user message floats in with a sheen sweeping
// its bubble (userMessageFloatIn + userMessageSheen), and a deleted
// message lifts away in smoke (messageSmokeLift) before it leaves the list.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/ledger"
)

// mpState is d4's motion bookkeeping (App.mp).
type mpState struct {
	entry map[string]*mpEntry   // user message id -> its entry motion, locked at first render
	smoke map[string]*mpSmoking // message id -> its delete smoke

	homeShown bool      // the new-chat hero drew since a thread pane did
	homeAt    time.Time // when it came in

	// The thread panes' fades, one per thread on screen: split panes
	// (chatview_split.go) draw several message panes a frame, and a single
	// "last pane" slot restarted the fade for each of them every frame, so
	// every pane of a split sat at opacity 0 (Discord: Lifesign, side chat).
	panes            map[string]*mpPaneFade
	frame, prevFrame time.Time // this frame's and the last frame's c.Now()
}

// mpPaneFade is one thread pane's fade: when it came in, and the last
// frame that drew it.
type mpPaneFade struct{ at, seen time.Time }

// mpEntryKind is ChatMessageCard's userEntryKind.
type mpEntryKind uint8

const (
	mpEntryNone  mpEntryKind = iota
	mpEntryFull              // message-user-entry: floatIn, sheen after .1s
	mpEntrySheen             // message-user-sheen-continue: sheen at once
)

type mpEntry struct {
	kind mpEntryKind
	at   time.Time // the first frame that drew it (zero until then)
	// An optimistic placeholder's thread and depth (depth -1: none), so
	// the server's row claimed by position finds its entry (mpEntryOf).
	thread string
	depth  int
}

// sentEntry is the entry of the optimistic placeholder server row m took
// the place of: by the optimisticId it echoes, else by the placeholder's
// thread and depth, as the ledger's positional claim matches them.
func (s *mpState) sentEntry(m *api.Message) *mpEntry {
	if ledger.IsOptimistic(m.ID) || m.Role() != "user" {
		return nil
	}
	if oid := m.Metadata.OptimisticID; oid != "" {
		if e := s.entry[oid]; e != nil {
			return e
		}
	}
	if m.Metadata.Depth == nil {
		return nil
	}
	for id, e := range s.entry {
		if e.thread == m.ThreadID && e.depth == *m.Metadata.Depth && ledger.IsOptimistic(id) {
			return e
		}
	}
	return nil
}

type mpSmoking struct {
	thread string
	at     time.Time // the first frame that drew it (zero until then)
}

const (
	mpFloatDur     = 450 * time.Millisecond  // --user-message-entry-duration
	mpSheenDur     = 900 * time.Millisecond  // userMessageSheen 0.9s
	mpSheenDelay   = 100 * time.Millisecond  // ... ease-out 0.1s
	mpEntryWindow  = 4000 * time.Millisecond // a message newer than this enters
	mpSmokeDur     = 600 * time.Millisecond  // --message-smoke-duration
	mpSmokeFinal   = 750 * time.Millisecond  // MESSAGE_SMOKE_DURATION_MS
	mpSmokeLift    = 20                      // --message-smoke-lift
	mpSmokeBlur    = 8
	mpSmokeGrow    = .1
	mpSheenOpacity = .55
)

var (
	mpFloatCurve = ui.CubicBezier(.22, 1, .36, 1)
	mpSmokeCurve = cssEase
	mpCSSEaseOut = ui.CubicBezier(0, 0, .58, 1)
)

func (a *App) mpS() *mpState {
	s := &a.mp
	if s.entry == nil {
		s.entry = map[string]*mpEntry{}
		s.smoke = map[string]*mpSmoking{}
	}
	return s
}

// mpFloatIn is userMessageFloatIn at linear time fraction u: from (y 18,
// scale .95, transparent, shadow 0 24 36 .15) to (y -4, scale 1.02,
// opaque, shadow 0 16 24 .1) at 70%, then to rest, each interval on
// cubic-bezier(.22,1,.36,1).
func mpFloatIn(u float32) (op, y, sc, shY, shBlur, shA float32) {
	u = min(max(u, 0), 1)
	if u < .7 {
		e := mpFloatCurve(u / .7)
		return e, 18 + (-4-18)*e, .95 + (1.02-.95)*e, 24 - 8*e, 36 - 12*e, .15 - .05*e
	}
	e := mpFloatCurve((u - .7) / .3)
	// The 100% keyframe omits box-shadow: it eases toward none.
	return 1, -4 * (1 - e), 1.02 - .02*e, 16 * (1 - e), 24 * (1 - e), .1 * (1 - e)
}

// mpSheen is userMessageSheen at linear time fraction u: x as a fraction
// of the bubble's width (-1.2 to 1.4 over the whole run) and opacity (0 to
// .55 at 30%, back to 0), every interval on CSS ease-out.
func mpSheen(u float32) (x, op float32) {
	u = min(max(u, 0), 1)
	x = -1.2 + 2.6*mpCSSEaseOut(u)
	if u < .3 {
		return x, mpSheenOpacity * mpCSSEaseOut(u/.3)
	}
	return x, mpSheenOpacity * (1 - mpCSSEaseOut((u-.3)/.7))
}

// mpSmoke is messageSmokeLift at linear time fraction u.
func mpSmoke(u float32) (op, y, sc, blur float32) {
	k := mpSmokeCurve(min(max(u, 0), 1))
	return 1 - k, -mpSmokeLift * k, 1 + mpSmokeGrow*k, mpSmokeBlur * k
}

// mpEntryOf locks message m's entry kind the first time it is drawn, as
// ChatMessageCard's useState initializer does: a message created in the
// last 4s floats in; the chat side of the new-chat handshake only sheens.
//
// The motion belongs to the send, not to the id the row has at the moment:
// a sent bubble is drawn first as its optimistic placeholder, and the
// server's row that takes its place a moment later has a new id. Keyed by
// id alone, that row was "first drawn" again, still inside the 4s window,
// and floated in a second time right after the first had settled. Electron
// kept one card across the swap by keying it on slotId (96b7f926c); the
// native port keyed this map on the id and lost that. The server's row
// echoes the placeholder's optimisticId (the ledger's exact claim), and a
// row claimed by position (same depth, user) is found through the
// placeholder's thread and depth: either way it takes the placeholder's
// entry over, timing and all, so the swap draws nothing new.
func (a *App) mpEntryOf(c *ui.Context, m *api.Message) *mpEntry {
	s := a.mpS()
	if e := s.entry[m.ID]; e != nil {
		return e
	}
	if e := s.sentEntry(m); e != nil {
		e.thread = "" // claimed: no later row takes it by position
		s.entry[m.ID] = e
		return e
	}
	e := &mpEntry{}
	if ledger.IsOptimistic(m.ID) {
		e.thread, e.depth = m.ThreadID, -1
		if m.Metadata.Depth != nil {
			e.depth = *m.Metadata.Depth
		}
	}
	switch {
	case msgMetaBool(m, "fromNewChatPreview"):
		e.kind = mpEntrySheen
	default:
		if t, ok := msgSentAt(m); ok && time.Since(t) < mpEntryWindow && time.Since(t) > -mpEntryWindow {
			e.kind = mpEntryFull
		}
	}
	e.at = c.Now()
	s.entry[m.ID] = e
	return e
}

// mpUserBubble plays the user bubble's entry on bubble b and returns it.
func (a *App) mpUserBubble(c *ui.Context, m *api.Message, b ui.Element) ui.Element {
	e := a.mpEntryOf(c, m)
	if e.kind == mpEntryNone {
		return b
	}
	el := c.Now().Sub(e.at)
	if e.kind == mpEntryFull && el < mpFloatDur {
		op, y, sc, shY, shBlur, shA := mpFloatIn(float32(el) / float32(mpFloatDur))
		b.Opacity(op).TransformOrigin(.5, .5).Scale(sc, sc).Translate(0, y)
		if shA > 0 {
			b.Shadow(0, shY, shBlur, 0, ui.RGBA(0, 0, 0, shA))
		}
		c.AnimationFrame()
	}
	return b
}

// mpUserSheen draws the sheen inside bubble b (a ::after over its
// padding box, clipped by it); call it last among b's children.
func (a *App) mpUserSheen(c *ui.Context, m *api.Message, b ui.Element) {
	e := a.mpS().entry[m.ID]
	if e == nil || e.kind == mpEntryNone {
		return
	}
	delay := time.Duration(0)
	if e.kind == mpEntryFull {
		delay = mpSheenDelay
	}
	el := c.Now().Sub(e.at) - delay
	if el >= mpSheenDur {
		return
	}
	c.AnimationFrame()
	if el <= 0 {
		return
	}
	x, op := mpSheen(float32(el) / float32(mpSheenDur))
	w := b.LayoutBounds().W
	ui.Box(c.Key(mpSheenKey{m.ID})).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(24, 4, 24, 24).
		IgnoreInput(true).Opacity(op).
		LinearGradient(ui.LinearGradient{From: ui.RGBA(255, 255, 255, .35), To: ui.RGBA(255, 255, 255, 0), Angle: 120}).
		TransformOrigin(.5, .5).Translate(x*w, 0).Skew(-12, 0)
}

type mpSheenKey struct{ id string }

// mpDeleteMessage starts message id's smoke: the tombstone lands now
// (postmortem/011: a snapshot may not revive it), the row lifts away for
// 600ms, and the list drops it after 750ms (ChatLayout's
// finalizeMessageDeletion).
func (a *App) mpDeleteMessage(ts *threadState, id string) {
	ts.ledger.AddTombstone(id)
	s := a.mpS()
	s.smoke[id] = &mpSmoking{thread: ts.id}
	time.AfterFunc(mpSmokeFinal, func() {
		a.update(func() { a.mpFinishSmoke(id) })
	})
}

// mpFinishSmoke takes a smoking message out of its thread.
func (a *App) mpFinishSmoke(id string) {
	s := a.mpS()
	sm := s.smoke[id]
	if sm == nil {
		return
	}
	delete(s.smoke, id)
	if ts := a.states[sm.thread]; ts != nil {
		a.removeMessages(ts, []string{id}, "delete")
	}
}

// mpSmoking reports whether message id is mid-smoke: the server's
// message_deleted echo waits for it.
func (a *App) mpSmoking(id string) bool {
	return a.mp.smoke[id] != nil
}

// mpRowSmoke lifts row away while its message smokes; inert meanwhile.
func (a *App) mpRowSmoke(c *ui.Context, row ui.Element, id string) {
	sm := a.mp.smoke[id]
	if sm == nil {
		return
	}
	if sm.at.IsZero() {
		sm.at = c.Now()
	}
	u := float32(c.Now().Sub(sm.at)) / float32(mpSmokeDur)
	op, y, sc, blur := mpSmoke(u)
	row.IgnoreInput(true).Opacity(op).TransformOrigin(.5, .5).Scale(sc, sc).Translate(0, y)
	if blur > 0 {
		row.Blur(blur)
	}
	if u < 1 {
		c.AnimationFrame()
	}
}

// ---- the chat pane's entrances ----

const (
	mpHeroDur   = 250 * time.Millisecond // .hero-fade 0.25s ease-out
	mpThreadDur = 120 * time.Millisecond // Chat.tsx: opacity 120ms cubic-bezier(.25,.1,.25,1)
)

// mpHeroFade is the new-chat hero's hero-fade on e (logo, heading,
// subtitle, composer: all at --hero-delay 0), counted from the frame the
// hero came in.
func (a *App) mpHeroFade(c *ui.Context, e ui.Element) ui.Element {
	s := &a.mp
	if !s.homeShown {
		s.homeShown, s.homeAt = true, c.Now()
	}
	u := float32(c.Now().Sub(s.homeAt)) / float32(mpHeroDur)
	if u < 1 {
		e.Opacity(mpCSSEaseOut(max(u, 0)))
		c.AnimationFrame()
	}
	return e
}

// mpFrame starts a frame of the pane fades (view.go, every frame): a
// pane the last frame did not draw comes in with a fade.
func (a *App) mpFrame(c *ui.Context) { a.mp.tick(c.Now()) }

func (s *mpState) tick(now time.Time) {
	if now == s.frame {
		return
	}
	s.prevFrame, s.frame = s.frame, now
	for k, f := range s.panes {
		if f.seen.Before(s.prevFrame) {
			delete(s.panes, k) // off screen since before the last frame
		}
	}
}

// mpThreadFade fades a thread's message pane in over 120ms, as Chat.tsx
// shows the messages container once the thread's content is ready.
func (a *App) mpThreadFade(c *ui.Context, pane ui.Element, id string) {
	s := &a.mp
	s.homeShown = false
	now := c.Now()
	s.tick(now)
	if s.panes == nil {
		s.panes = map[string]*mpPaneFade{}
	}
	// A pane comes in when the last frame did not draw it: a thread opened,
	// or one shown again after the hero or another page.
	f := s.panes[id]
	if f == nil || (f.seen != s.frame && f.seen != s.prevFrame) {
		f = &mpPaneFade{at: now}
		s.panes[id] = f
	}
	f.seen = now
	u := float32(now.Sub(f.at)) / float32(mpThreadDur)
	if u < 1 {
		pane.Opacity(cssEase(max(u, 0)))
		c.AnimationFrame()
	}
}
