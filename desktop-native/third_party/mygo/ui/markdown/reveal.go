package markdown

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/ui"
)

// Reveal is how Stream shows text as it comes: rather than in the bursts
// a network delivers, at an even pace, a unit at a time, each fading in,
// as the chat apps show replies. What came shows over the time the stream
// takes between bursts, CatchUp at least and a second at most, so that a
// slow model's words flow on until the next burst rather than all showing
// in a quarter of a second and then nothing until it.
type Reveal struct {
	// Unit is what shows at a time: a word by default.
	Unit RevealUnit
	// CatchUp is how long text that came waits at most before it shows:
	// 250 ms when zero. Text comes in faster the more there is waiting.
	CatchUp time.Duration
	// Fade is how long text takes to fade in: 300 ms when zero, none when
	// negative, nor when the desktop asks for less motion.
	Fade time.Duration
	// Ease is the curve of the fade: a cubic ease-out when nil.
	Ease ui.Easing
	// FrameRate, when set, is how many frames a second the text revealing
	// and fading in asks for (Context.AnimationFrameRate), rather than one
	// at each of the display's refreshes.
	FrameRate float32
	// Observe, when set, hears each frame of a view streaming or revealing
	// text, and the frame after: how many bytes of src show, and whether
	// the stream is still coming. A debug overlay reads the pace from it.
	Observe func(src string, shown int, streaming bool)
}

// RevealUnit is what Reveal shows at a time.
type RevealUnit uint8

const (
	// ByWord shows a word and the spaces after it at a time. In Chinese
	// and Japanese, written without spaces, each ideograph and kana is a
	// word.
	ByWord RevealUnit = iota
	// ByCharacter shows a character at a time.
	ByCharacter
	// BySentence shows a sentence at a time, once it is complete: up to
	// a period, a question or exclamation mark followed by a space, an
	// ideographic full stop, or the end of a line.
	BySentence
	// ByLine shows a line at a time, once it is complete.
	ByLine
	// ByParagraph shows a paragraph, a block between blank lines, at a
	// time, once it is complete.
	ByParagraph
	// AtOnce shows text as it comes, without pacing.
	AtOnce
)

// DefaultReveal is the Reveal of Stream without Options.Reveal.
var DefaultReveal = Reveal{}

// revealState is how much of the source a view shows, and since when
// what it shows came in.
type revealState struct {
	// revealing tells a stream being revealed, or done with text left to
	// reveal.
	revealing bool
	src       string
	shown     int
	carry     float64
	last      time.Time
	marks     []revealMark

	// arrived is when the stream last brought more text, gap how long it
	// takes between bursts (a moving average), and rate the bytes a second
	// shown until the next burst.
	arrived time.Time
	gap     time.Duration
	rate    float64
	fade    time.Duration

	// observed tells that Observe heard the last frame.
	observed bool
}

// revealMark notes that the source from at on showed at time t.
type revealMark struct {
	at int
	t  time.Time
}

// step returns how much of src shows this frame, and whether more is to
// come in.
func (rs *revealState) step(c *ui.Context, src string, streaming bool, r *Reveal) (int, bool) {
	return rs.stepAt(c.Now(), src, streaming, r)
}

// revealMaxGap is the longest a burst's text takes to show; a stream
// quiet for longer (a tool running, the model thinking) is paused, and
// the gap is not its pace.
const revealMaxGap = time.Second

func (rs *revealState) stepAt(now time.Time, src string, streaming bool, r *Reveal) (int, bool) {
	if r == nil {
		r = &DefaultReveal
	}
	// Text a stream left to reveal still comes in once it is done; other
	// text a finished view is given shows at once, as does an edit.
	edited := rs.shown > len(src) || !strings.HasPrefix(src, rs.src[:rs.shown])
	pending := rs.revealing && rs.shown < len(rs.src) && !edited
	burst := streaming && !edited && len(src) > len(rs.src)
	rs.src = src
	if !streaming && !pending || r.Unit == AtOnce || edited {
		rs.shown, rs.last, rs.revealing = len(src), now, streaming
		rs.arrived, rs.gap, rs.rate = time.Time{}, 0, 0
		return rs.shown, false
	}
	if burst {
		if !rs.arrived.IsZero() {
			if g := now.Sub(rs.arrived); g <= revealMaxGap {
				if rs.gap == 0 {
					rs.gap = g
				} else {
					rs.gap = (rs.gap*2 + g) / 3
				}
			}
		}
		rs.arrived = now
		rs.rate = 0 // set anew for what is waiting now
	}
	rs.revealing = true
	target := len(src)
	if streaming && r.Unit != ByWord && r.Unit != ByCharacter {
		// Only complete sentences, lines or paragraphs, while more is
		// coming.
		target = rs.shown
		for i := rs.shown; ; {
			e := unitEnd(src, i, len(src), r.Unit)
			if e < 0 {
				break
			}
			target, i = e, e
		}
	}
	if rs.shown >= target {
		// Nothing to show until more text comes, which builds a frame.
		rs.last = now
		return rs.shown, false
	}
	dt := now.Sub(rs.last)
	if rs.last.IsZero() || dt > 100*time.Millisecond {
		dt = 16 * time.Millisecond
	}
	rs.last = now
	catchUp := r.CatchUp
	if catchUp <= 0 {
		catchUp = 250 * time.Millisecond
	}
	backlog := target - rs.shown
	rate := rs.rate
	if !streaming || rate == 0 {
		// As many bytes a second as show the backlog by when the next
		// burst is due: within catchUp for a fast stream, and at least a
		// few hundred then, so that a trickle does not crawl; over the
		// gap between bursts for a slow one, so that its words keep
		// coming rather than all at once and then none. Done streaming,
		// what is left shows within catchUp. The rate holds until the
		// next burst: worked out again each frame from the backlog left,
		// it would slow down as it went.
		over := catchUp
		if streaming && rs.gap > catchUp {
			over = min(rs.gap, revealMaxGap)
		}
		rate = float64(backlog) / over.Seconds()
		if over == catchUp {
			rate = max(rate, 240)
		}
		if streaming {
			rs.rate = rate
		}
	}
	rs.carry += rate * dt.Seconds()
	n := int(rs.carry)
	if n == 0 {
		return rs.shown, true
	}
	next := min(rs.shown+n, target)
	next = snap(src, next, target, r.Unit)
	// What showed is charged, the rest of the word past the bytes due
	// too: charged only n, a word a byte was due of came out whole each
	// time, and the text ran several times the rate.
	rs.carry -= float64(max(next-rs.shown, n))
	if next > rs.shown {
		rs.marks = append(rs.marks, revealMark{rs.shown, now})
		rs.shown = next
	}
	if rs.shown >= target {
		rs.carry = min(rs.carry, 0)
	}
	return rs.shown, rs.shown < len(src)
}

// snap moves offset i of src forward to the end of the unit it is in.
func snap(src string, i, target int, u RevealUnit) int {
	switch u {
	case ByWord:
		// Up to a space, or to an ideograph or a kana, each a word: past
		// the one i is at or inside, else up to the next.
		at := i
		for i > 0 && i < len(src) && !utf8.RuneStart(src[i]) {
			i--
		}
		for i < target && src[i] != ' ' && src[i] != '\n' {
			r, n := utf8.DecodeRuneInString(src[i:])
			if text.StandsAlone(r) {
				if i <= at {
					i += n
				}
				break
			}
			i += n
		}
		i = min(i, target)
		for i < target && (src[i] == ' ' || src[i] == '\n') {
			i++
		}
	case BySentence, ByLine, ByParagraph:
		if e := unitEnd(src, i, target, u); e >= 0 {
			i = e
		} else {
			i = target
		}
	}
	for i < target && !utf8.RuneStart(src[i]) {
		i++
	}
	return i
}

// unitEnd returns where the first sentence, line or paragraph of src
// ending after i and by limit ends, or -1.
func unitEnd(src string, i, limit int, u RevealUnit) int {
	switch u {
	case ByLine:
		if k := strings.IndexByte(src[i:limit], '\n'); k >= 0 {
			return i + k + 1
		}
	case ByParagraph:
		if k := strings.Index(src[i:limit], "\n\n"); k >= 0 {
			return i + k + 2
		}
	case BySentence:
		for j := i; j < limit; {
			r, n := utf8.DecodeRuneInString(src[j:limit])
			j += n
			switch r {
			case '\n':
				return j
			case '.', '!', '?', '…':
				// Closing quotes and brackets go with it, then a space.
				for j < limit && strings.IndexByte(`"')]*_`, src[j]) >= 0 {
					j++
				}
				if j < limit && (src[j] == ' ' || src[j] == '\n') {
					return j + 1
				}
			case '。', '！', '？':
				return j
			}
		}
	}
	return -1
}

// fader returns the opacity of text at a source offset as it fades in,
// or nil when nothing fades.
func (rs *revealState) fader(c *ui.Context, r *Reveal) func(src int) float32 {
	return rs.fadeAt(c.Now(), c.Preferences().ReduceMotion, r)
}

func (rs *revealState) fadeAt(now time.Time, reduceMotion bool, r *Reveal) func(src int) float32 {
	if r == nil {
		r = &DefaultReveal
	}
	fade := r.Fade
	if fade == 0 {
		fade = 300 * time.Millisecond
	}
	// Marks done fading are gone.
	k := 0
	for k < len(rs.marks) && (fade < 0 || now.Sub(rs.marks[k].t) >= fade) {
		k++
	}
	rs.marks = append(rs.marks[:0], rs.marks[k:]...)
	if len(rs.marks) == 0 || fade < 0 || reduceMotion {
		rs.marks = rs.marks[:0]
		return nil
	}
	rs.fade = fade
	marks := rs.marks
	ease := r.Ease
	if ease == nil {
		ease = easeOut
	}
	return func(src int) float32 {
		if src < marks[0].at {
			return 1
		}
		// The last mark at or before src.
		lo, hi := 0, len(marks)
		for lo < hi {
			m := (lo + hi) / 2
			if marks[m].at <= src {
				lo = m + 1
			} else {
				hi = m
			}
		}
		age := now.Sub(marks[lo-1].t)
		a := float32(age) / float32(fade)
		// Quantized to 32 rounded steps so same-age spans coalesce without
		// truncating early fade frames to invisible.
		return min(1, float32(int(ease(min(a, 1))*32+0.5))/32)
	}
}

func easeOut(t float32) float32 {
	t = min(max(t, 0), 1)
	u := 1 - t
	return 1 - u*u*u
}

// fading reports whether text still fades in.
func (rs *revealState) fading() bool { return len(rs.marks) > 0 }
