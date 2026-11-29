package app

// PromptInputTextarea's custom caret (prompt-input.tsx, index.css
// .prompt-custom-caret / .prompt-caret-trail), unless ui.useSystemCaret:
//
//   - a 2.5 × 1.2em bar, radius 1, in the primary colour (light:
//     oklch(from primary l+.02 c+.02 h-20)) with a 4px glow at 40%;
//   - it blinks (opacity 1 → .3 → 1 over 1.2s, ease-in-out) and rests solid
//     8s after it last moved; hidden while unfocused or over a selection;
//   - typing and the caret keys snap it (the prediction path), so do line
//     changes; a click on the same line glides it 120ms
//     cubic-bezier(.22,1,.36,1);
//   - a horizontal move on the same line that is not typing leaves a
//     trail: a gradient up to 96 wide that fades from .6 and shrinks
//     towards the caret in 180ms, at most one per 32ms.
//
// The caret is painted in a DrawCaret part, so its blink repaints only
// itself.

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	czCaretW      = 2.5
	czCaretGlide  = 120 * time.Millisecond
	czCaretBlink  = 1200 * time.Millisecond
	czCaretRest   = 8 * time.Second
	czTrailDur    = 180 * time.Millisecond
	czTrailMaxW   = 96
	czTrailMinGap = 32 * time.Millisecond
)

var czCaretEase = ui.CubicBezier(0.22, 1, 0.36, 1)

// czCaretMove is how the next move of the caret goes.
type czCaretMove int

const (
	czMoveOther   czCaretMove = iota // a reflow: snap
	czMoveTyped                      // the text changed: snap, no trail
	czMoveKey                        // a caret key: snap, trail
	czMovePointer                    // a click: glide, trail
)

type czTrail struct {
	x, w, y float32
	right   bool
	at      time.Time
}

type czCaretState struct {
	key            string
	text           string
	anchor, caret  int
	focused        bool
	visible        bool
	next           czCaretMove
	placed         bool
	x, y, fromX    float32
	glideAt        time.Time
	gliding        bool
	moved          time.Time
	restamp        bool
	trails         []czTrail
	lastTrail      time.Time
	color, glow    ui.Color
	trail          ui.Color
	h              float32
	paletteFor     ui.Color
	paletteForDark bool
	seen           int // the czCaretSet frame it was last built in
}

// czCaretSet is an App's carets, one per composer: a side chat or split
// pane has its own composer beside the thread's, and with one shared state
// the composer built last decided for both — the main composer's caret was
// gone while it had focus and took typing (X: @qsx08148863).
type czCaretSet struct {
	byKey   map[string]*czCaretState
	frame   int
	frameAt time.Time
	last    string // the composer focused last
}

var (
	czCaretsMu sync.Mutex
	czCarets   = map[*App]*czCaretSet{}
)

// czCaretFor is the caret of the composer for key, as of the frame at now.
// A composer that was not built in the frame before starts over, as a
// switch of thread did when there was one caret.
func (a *App) czCaretFor(key string, now time.Time) *czCaretState {
	czCaretsMu.Lock()
	defer czCaretsMu.Unlock()
	set := czCarets[a]
	if set == nil {
		set = &czCaretSet{byKey: map[string]*czCaretState{}}
		czCarets[a] = set
	}
	if !now.Equal(set.frameAt) {
		set.frame, set.frameAt = set.frame+1, now
		if len(set.byKey) > 8 {
			for k, s := range set.byKey {
				if set.frame-s.seen > 2 {
					delete(set.byKey, k)
				}
			}
		}
	}
	s := set.byKey[key]
	if s == nil {
		s = &czCaretState{key: key}
		set.byKey[key] = s
	} else if s.seen < set.frame-1 {
		s.placed, s.next, s.trails = false, czMoveOther, nil
	}
	s.seen = set.frame
	return s
}

// czCaretOf is the caret of the composer focused last.
func (a *App) czCaretOf() *czCaretState {
	czCaretsMu.Lock()
	defer czCaretsMu.Unlock()
	if set := czCarets[a]; set != nil {
		if s := set.byKey[set.last]; s != nil {
			return s
		}
	}
	return &czCaretState{}
}

// czCaret gives the composer's textarea (font size fs) the custom caret;
// composer.go calls it once the textarea is built.
func (a *App) czCaret(c *ui.Context, p *theme.Palette, ta ui.Element, key, text string, fs float32) {
	if on, _ := a.polSetting("ui", "useSystemCaret").(bool); on {
		return
	}
	s := a.czCaretFor(key, c.Now())
	ta.CaretWidth(0)
	focused := ta.Focused()
	if focused {
		czCaretsMu.Lock()
		czCarets[a].last = key
		czCaretsMu.Unlock()
	}
	anchor, caret := ta.TextAnchorCaret()
	switch {
	case !s.placed && s.text == "" && s.caret == 0:
		s.next = czMoveOther
	case text != s.text:
		s.next = m1CaretTypedMove(s, s.text, text, c.Now()) // m1_caret_typed.go
	case caret != s.caret:
		if ta.Pressed() || ta.Dragging() {
			s.next = czMovePointer
		} else {
			s.next = czMoveKey
		}
	}
	if focused && (!s.focused || caret != s.caret || text != s.text) {
		s.restamp = true // the rest timer restarts with every update, at the frame's time
	}
	s.key, s.text, s.anchor, s.caret, s.focused = key, text, anchor, caret, focused
	s.visible = focused && anchor == caret
	s.h = 1.2 * fs
	if s.paletteFor != p.Primary || s.paletteForDark != p.Dark {
		s.paletteFor, s.paletteForDark = p.Primary, p.Dark
		s.color, s.trail = p.Primary, p.Primary
		if !p.Dark {
			s.color = czOklchShift(p.Primary, 0.02, 0.02, -20)
			s.trail = czOklchShift(p.Primary, 0.06, 0.05, -30)
		}
		s.glow = p.Primary.Alpha(0.4)
	}
	ta.DrawCaret(func(pt *ui.Painter, box, r ui.Rect) { s.paint(pt, box, r) })
}

func (s *czCaretState) paint(pt *ui.Painter, box, r ui.Rect) {
	now := pt.Now()
	if s.restamp {
		s.moved, s.restamp = now, false
	}
	if !s.visible {
		return
	}
	x, y := r.X, r.Y+(r.H-s.h)/2
	if !s.placed || x != s.x || y != s.y {
		s.move(x, y, now)
	}
	cx := s.x
	if s.gliding {
		t := float32(now.Sub(s.glideAt)) / float32(czCaretGlide)
		if t < 1 {
			cx = s.fromX + (s.x-s.fromX)*czCaretEase(t)
			pt.AnimationFrame()
		} else {
			s.gliding = false
		}
	}
	op := float32(1)
	if since := now.Sub(s.moved); since < czCaretRest {
		// n1: 36857e1d hold-then-fade blink
		op = n1CaretBlinkFrame(pt, since)
	}
	pt.Clip(box, 0, func() {
		kept := s.trails[:0]
		for _, tr := range s.trails {
			t := float32(now.Sub(tr.at)) / float32(czTrailDur)
			if t >= 1 {
				continue
			}
			kept = append(kept, tr)
			e := czCaretEase(t)
			w := tr.w * (1 - e)
			tx := tr.x
			from, to := ui.Transparent, s.trail
			if tr.right {
				tx = tr.x + tr.w - w // origin right
			} else {
				from, to = s.trail, ui.Transparent
			}
			if w > 0.1 {
				g := ui.LinearGradient{From: from, To: to, Angle: 90}
				g.From, g.To = g.From.Alpha(0.6*(1-e)), g.To.Alpha(0.6*(1-e))
				pt.FillGradient(ui.Rect{X: tx, Y: tr.y, W: w, H: s.h}, g, 1)
			}
			pt.AnimationFrame()
		}
		s.trails = kept
		rc := ui.Rect{X: cx, Y: s.y, W: czCaretW, H: s.h}
		pt.Shadow(rc, 1, 0, 0, 4, 0, s.glow.Alpha(op))
		pt.Fill(rc, s.color.Alpha(op), 1)
	})
}

// move takes the caret to x, y as updateCaretPosition does.
func (s *czCaretState) move(x, y float32, now time.Time) {
	first := !s.placed
	sameLine := !first && math.Abs(float64(y-s.y)) < 0.5
	kind := s.next
	s.next = czMoveOther
	if sameLine && math.Abs(float64(x-s.x)) >= 1 && (kind == czMoveKey || kind == czMovePointer) {
		s.addTrail(s.x, x, y, now)
	}
	if sameLine && kind == czMovePointer {
		from := s.x
		if s.gliding {
			if t := float32(now.Sub(s.glideAt)) / float32(czCaretGlide); t < 1 {
				from = s.fromX + (s.x-s.fromX)*czCaretEase(t)
			}
		}
		s.fromX, s.glideAt, s.gliding = from, now, true
	} else {
		s.gliding = false
	}
	s.x, s.y, s.placed = x, y, true
}

func (s *czCaretState) addTrail(from, to, y float32, now time.Time) {
	if now.Sub(s.lastTrail) < czTrailMinGap {
		return
	}
	right := to > from
	w := min(float32(math.Abs(float64(to-from))), czTrailMaxW)
	if w < 2 {
		return
	}
	s.lastTrail = now
	x := to
	if right {
		x = to - w
	}
	s.trails = append(s.trails, czTrail{x: x, w: w, y: y, right: right, at: now})
}

// czOklchShift is CSS's oklch(from c calc(l + dl) calc(c + dc) calc(h + dh)).
func czOklchShift(c ui.Color, dl, dc, dh float64) ui.Color {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	sq := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	L := 0.2104542553*l + 0.7936177850*m - 0.0040720468*sq
	A := 1.9779984951*l - 2.4285922050*m + 0.4505937099*sq
	B := 0.0259040371*l + 0.7827717662*m - 0.8086757660*sq
	C := math.Hypot(A, B)
	H := math.Atan2(B, A)
	L, C, H = L+dl, max(C+dc, 0), H+dh*math.Pi/180
	A, B = C*math.Cos(H), C*math.Sin(H)
	l = L + 0.3963377774*A + 0.2158037573*B
	m = L - 0.1055613458*A - 0.0638541728*B
	sq = L - 0.0894841775*A - 1.2914855480*B
	l, m, sq = l*l*l, m*m*m, sq*sq*sq
	enc := func(x float64) uint8 {
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		return uint8(math.Round(min(max(x, 0), 1) * 255))
	}
	return ui.RGBA(enc(4.0767416621*l-3.3077115913*m+0.2309699292*sq),
		enc(-1.2684380046*l+2.6097574011*m-0.3413193965*sq),
		enc(-0.0041960863*l-0.7034186147*m+1.7076147010*sq), float32(c.A)/255)
}
