package app

// ThreadTitle (m1): the title's phases as ThreadTitle.tsx plays them,
// which the sidebar row and the TitleBar's collapsed title share.
//
//   - thinking: from title_generating {isGeneratingTitle: true}; the row's
//     title is .shimmer-text (m1_shimmer.go), the TitleBar's (disableShimmer)
//     .thread-title-thinking: opacity 1 → .55 → 1 over 1.6s ease-in-out,
//     paused behind another app. It lasts at least 500ms.
//   - deleting: when title_generated brings the new title, the shown text
//     loses its characters over 85ms each, easeInQuart, with the caret.
//   - typing: the new title comes in over 95ms a character, easeOutQuart.
//
// The caret (.thread-title-caret) is 2px by 1.1em at the text's right edge,
// gliding there over 0.1s cubic-bezier(.22,1,.36,1); while it shows it
// carries trail-shrink then trail-grow, so its animation is
// thread-caret-glow (0.8s, two primary glows breathing) and its ::before
// trail plays once per class: 24px at .8 fading and shrinking to the
// right over .16s, then 20px at .7 over .14s, both (.22,1,.36,1).
// The delete dust (titleDeleteDust.ts) is w8_dust.go's.

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type m1TitlePhase int

const (
	m1TitleIdle m1TitlePhase = iota
	m1TitleThinking
	m1TitleDeleting
	m1TitleTyping
)

const (
	m1TitleDelChar  = 85 * time.Millisecond
	m1TitleTypeChar = 95 * time.Millisecond
	m1TitleThinkMin = 500 * time.Millisecond
	m1TitlePulse    = 1600 * time.Millisecond
)

// m1TitleAnim is one thread's title animation.
type m1TitleAnim struct {
	gen      bool // isGenerating: title_generating said so
	phase    m1TitlePhase
	thinkAt  time.Time
	hasNew   bool // newTitle: title_generated's, until the typing ends
	newTitle string
	shown    string // displayText, while it differs from the thread's title
	from, to []rune
	at       time.Time // the typewriter's start
}

// m1Titles is every animating thread's title, by id.
var m1Titles = map[string]*m1TitleAnim{}

// m1TitleGenerating is title_generating.
func m1TitleGenerating(id string, on bool) {
	s := m1Titles[id]
	if s == nil {
		if !on {
			return
		}
		s = &m1TitleAnim{}
		m1Titles[id] = s
	}
	s.gen = on
}

// m1TitleGenerated is title_generated, old the title shown before it.
func m1TitleGenerated(id, old, title string) {
	s := m1Titles[id]
	if s == nil {
		s = &m1TitleAnim{shown: old}
		m1Titles[id] = s
	} else if s.phase == m1TitleIdle || s.phase == m1TitleThinking {
		s.shown = old
	}
	s.gen, s.hasNew, s.newTitle = false, true, title
}

// m1TitleState is the title's phase, the text it shows and, while the
// caret shows, its phase start, at this build.
func m1TitleState(c *ui.Context, id, title string) (m1TitlePhase, string, *m1TitleAnim) {
	s := m1Titles[id]
	if s == nil {
		return m1TitleIdle, title, nil
	}
	now := c.Now()
	if s.phase == m1TitleIdle && s.shown == "" {
		s.shown = title
	}
	if s.gen && s.phase == m1TitleIdle {
		s.phase, s.thinkAt = m1TitleThinking, now
	}
	if !s.gen && !s.hasNew && s.phase == m1TitleThinking {
		s.phase = m1TitleIdle
	}
	switch {
	case s.hasNew && s.phase == m1TitleThinking:
		start := s.thinkAt.Add(m1TitleThinkMin)
		if now.Before(start) {
			c.After(start.Sub(now))
			break
		}
		s.begin(start)
	case s.hasNew && s.phase == m1TitleIdle:
		s.begin(now)
	}
	if s.phase == m1TitleDeleting || s.phase == m1TitleTyping {
		w8Before, w8WasDel := s.shown, s.phase == m1TitleDeleting
		s.step(now)
		w8DustStep(id, s, w8Before, w8WasDel, now) // w8_dust.go: the delete dust
		if s.phase != m1TitleIdle {
			c.AnimationFrame()
		}
	}
	if s.phase == m1TitleIdle && !s.hasNew && !s.gen {
		delete(m1Titles, id)
		return m1TitleIdle, title, nil
	}
	if s.phase == m1TitleIdle && !s.hasNew {
		s.shown = title
	}
	return s.phase, s.shown, s
}

// begin is startTypewriterAnimation at t.
func (s *m1TitleAnim) begin(t time.Time) {
	if s.newTitle == s.shown {
		s.phase, s.hasNew = m1TitleIdle, false
		return
	}
	s.from, s.to, s.at = []rune(s.shown), []rune(s.newTitle), t
	s.phase = m1TitleDeleting
}

// step is animateTypewriter's frame at now.
func (s *m1TitleAnim) step(now time.Time) {
	el := now.Sub(s.at)
	del := time.Duration(len(s.from)) * m1TitleDelChar
	if el < del {
		p := float64(el) / float64(del)
		e := p * p * p * p
		n := int(float64(len(s.from))*(1-e) + .5)
		s.phase, s.shown = m1TitleDeleting, string(s.from[:n])
		return
	}
	el -= del
	typ := time.Duration(len(s.to)) * m1TitleTypeChar
	if el >= typ {
		s.phase, s.hasNew, s.shown = m1TitleIdle, false, string(s.to)
		return
	}
	p := 1 - float64(el)/float64(typ)
	e := 1 - p*p*p*p
	n := int(float64(len(s.to))*e + .5)
	s.phase, s.shown = m1TitleTyping, string(s.to[:n])
}

// typeAt is when the typing began.
func (s *m1TitleAnim) typeAt() time.Time {
	return s.at.Add(time.Duration(len(s.from)) * m1TitleDelChar)
}

// m1TitleText is the thread title's text at this build: the typewriter's
// while it runs.
func m1TitleText(c *ui.Context, id, title string) string {
	_, shown, _ := m1TitleState(c, id, title)
	if shown == "" {
		return "​" // ThreadTitle keeps a line box while every character is gone
	}
	return shown
}

type m1TitlePulseKey struct{}

// m1TitlePulseAlpha is the thinking title's opacity once its pulse ran
// for ran: 1 → .55 → 1 over m1TitlePulse, m1BreatheEase each way.
func m1TitlePulseAlpha(ran time.Duration) float32 {
	t := float32(ran%m1TitlePulse) / float32(m1TitlePulse)
	k := t * 2
	if k > 1 {
		k = 2 - k
	}
	return 1 - .45*m1BreatheEase(k)
}
type m1CaretXKey struct{}
type m1CaretGlowKey struct{}

// m1TitleDecorate dresses the title element el (textSm, medium) of thread
// id: the shimmer (sidebar) or the pulse (TitleBar, pulse true) while it
// thinks, and the caret while it deletes and types; centered tells the
// TitleBar's text-center.
func m1TitleDecorate(c *ui.Context, p *theme.Palette, el ui.Element, id, title string, pulse, centered bool) {
	ph, shown, s := m1TitleState(c, id, title)
	dust := w8DustPainter(c, p, id, centered) // w8_dust.go
	switch ph {
	case m1TitleThinking:
		if pulse {
			// The pulse fades the title as it paints (ui PaintAlpha),
			// asking for the endless animations' next frame itself: the
			// title alone paints again, where Opacity built the whole
			// window 30 times a second while a title was being written.
			ran, running := m1PausedClockFor(c, el, m1TitlePulseKey{}) // m1_loop.go: paused behind another app
			el.PaintAlpha(func(pt *ui.Painter) float32 {
				now := pt.Now()
				if running {
					pt.After(d1LoopNext(now))
				}
				return m1TitlePulseAlpha(ran(now))
			})
			return
		}
		col := p.Foreground.Alpha(.45)
		if m1ShimmerRuns(c) {
			col = p.Foreground
		}
		w, _ := c.MeasureText(0, ui.Span{Text: shown, Size: textSm, Weight: 500})
		m1ShimmerOnText(c, el.TextColor(col), w) // m1_shimmer.go: the band crosses the glyphs only
		return
	case m1TitleDeleting, m1TitleTyping:
	default:
		if dust != nil {
			el.DrawOver(dust)
		}
		return
	}
	now := c.Now()
	w, _ := c.MeasureText(0, ui.Span{Text: shown, Size: textSm, Weight: 500})
	x := el.AnimateWith(m1CaretXKey{}, w, 100*time.Millisecond, m1RevealEase)
	caret, trail := p.Primary, czOklchShift(p.Primary, .08, .06, -25)
	if !p.Dark {
		caret = czOklchShift(p.Primary, .02, .02, -20)
	} else {
		trail = p.Primary
	}
	// The trail of this phase: trail-shrink at the delete, trail-grow at
	// the typing, each played once.
	tw, tdur, tat := float32(24), 160*time.Millisecond, s.at
	if ph == m1TitleTyping {
		tw, tdur, tat = 20, 140*time.Millisecond, s.typeAt()
	}
	tk := float32(1)
	if el := now.Sub(tat); el < tdur {
		tk = m1RevealEase(float32(el) / float32(tdur))
	}
	gradA, op := float32(.7), float32(.8) // the gradient's alpha, the keyframes' first opacity
	if ph == m1TitleTyping {
		gradA, op = .6, .7
	}
	glow := float32(now.Sub(s.at)%(800*time.Millisecond)) / float32(800*time.Millisecond)
	gk := glow * 2
	if gk > 1 {
		gk = 2 - gk
	}
	gk = m1BreatheEase(gk)
	el.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		left := r.X
		if centered {
			left = r.X + (r.W-w)/2
		}
		size := float32(textSm)
		h := size * 1.1
		cr := ui.Rect{X: left + x, Y: r.Y + r.H/2 - h/2, W: 2, H: h}
		if tk < 1 {
			sw := tw * (1 - tk)
			pt.FillGradient(ui.Rect{X: cr.X - sw, Y: cr.Y, W: sw, H: h}, ui.LinearGradient{
				From: trail.Alpha(0), To: trail.Alpha(gradA * op * (1 - tk)), Angle: 90,
			}, 1)
		}
		// thread-caret-glow: CSS paints its first shadow on top.
		pt.Shadow(cr, 1, 0, 0, 8+8*gk, 0, p.Primary.Alpha(.2+.1*gk))
		pt.Shadow(cr, 1, 0, 0, 4+4*gk, 0, p.Primary.Alpha(.4+.2*gk))
		pt.Fill(cr, caret, 1)
		if dust != nil {
			dust(pt, r)
		}
	})
}
