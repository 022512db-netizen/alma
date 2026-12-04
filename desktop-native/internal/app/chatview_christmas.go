package app

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ChristmasEffects.tsx and ChristmasContext.tsx: a thread whose assistant
// wrote the <--Christmas--> marker snows, during Christmas (Dec 24 from
// 18:30, Dec 25 all day), with Jingle Bells playing; the marker shows a
// knitted stocking holding the snow and music toggles.

// cvRem is DIPs per Tailwind spacing pixel: the app's root font size is
// 13px, so rem-based classes (p-0.5, w-3.5, gap-0.5) are 0.8125 of their
// nominal px, while px literals (canvas, inline styles) are DIPs 1:1.
const cvRem = 0.8125

const (
	cvXmasMarker      = "<--Christmas-->"
	cvXmasMusicURL    = "https://assets.alma.now/audios/Vienna%20Boys'%20Choir-Jingle%20Bells.m4a"
	cvXmasMusicVolume = 0.7
	cvXmasEffectKey   = "christmas-effect-enabled"
	cvXmasMutedKey    = "christmas-music-muted"
	cvFlakesDark      = 150
	cvFlakesLight     = 220 // more in light mode, for visibility
)

// cvXmasNow is the clock isChristmasTime reads; tests and refs pin it.
var cvXmasNow = time.Now

// cvIsChristmasTime is isChristmasTime.
func cvIsChristmasTime() bool {
	now := cvXmasNow()
	if now.Month() != time.December {
		return false
	}
	switch now.Day() {
	case 25:
		return true
	case 24:
		h, m := now.Hour(), now.Minute()
		return h > 18 || (h == 18 && m >= 30)
	}
	return false
}

type cvFlake struct {
	x, y, radius, speed, wind, opacity, wobble, wobbleSpeed, drift float32
}

// cvChristmas is ChristmasContext's state, with the snowfall's.
type cvChristmas struct {
	loaded         bool
	effect, muted  bool
	threads        map[string]bool
	scanned        map[string]int // thread → the message signature last scanned
	music          *audio.Player
	musicLoad      bool
	playing        bool
	controlSeen    map[string]time.Time
	flakes         [cvFlakesLight]cvFlake
	nflakes        int
	fw, fh         float32
	dark           bool
	t              float32
	last           time.Time
	stops          [3]ui.GradientStop
	drawSnow       func(*ui.Painter, ui.Rect)
	accum          map[cvSnowKey]*cvSnowAccum
	accumSparkleAt time.Time
	hd             map[string]hdcXmasScan // herdr chats, by pane key (hdc_xmas.go)
}

func (x *cvChristmas) load() {
	if x.loaded {
		return
	}
	x.loaded = true
	x.effect = cvLocalBool(cvXmasEffectKey, true)
	x.muted = cvLocalBool(cvXmasMutedKey, false)
	x.threads = map[string]bool{}
	x.scanned = map[string]int{}
	x.controlSeen = map[string]time.Time{}
	x.accum = map[cvSnowKey]*cvSnowAccum{}
	x.drawSnow = x.paintSnow
}

func cvLocalBool(key string, def bool) bool {
	v, ok := cvLocalGet(key)
	if !ok {
		return def
	}
	return v == "true"
}

// cvXmas returns the window's Christmas state, loaded.
func (a *App) cvXmas() *cvChristmas {
	x := &a.cvApp().xmas
	x.load()
	return x
}

// cvChristmasThread is isChristmasThread: the current thread wrote the
// marker, and it is still Christmas.
func (a *App) cvChristmasThread() bool {
	if a.current == "" || !cvIsChristmasTime() {
		return false
	}
	x := a.cvXmas()
	if x.threads[a.current] {
		return true
	}
	// Chat.tsx's detection effect, rerun only when the messages change.
	ts := a.states[a.current]
	if ts == nil || ts.data == nil {
		return false
	}
	msgs := ts.data.Messages
	sig := len(msgs)
	if n := len(msgs); n > 0 {
		for _, pt := range msgs[n-1].Message.Parts {
			sig = sig*31 + len(pt.Text)
		}
	}
	if s, ok := x.scanned[a.current]; ok && s == sig {
		return false
	}
	x.scanned[a.current] = sig
	for i := range msgs {
		m := &msgs[i].Message
		if m.Role != "assistant" {
			continue
		}
		for j := range m.Parts {
			if m.Parts[j].Type == "text" && strings.Contains(m.Parts[j].Text, cvXmasMarker) {
				x.threads[a.current] = true
				return true
			}
		}
	}
	return false
}

// cvChristmasOnScreen is the chat on screen is a Christmas one: an Alma
// thread with the marker, or a herdr chat with a greeting (hdc_xmas.go).
func (a *App) cvChristmasOnScreen() bool {
	return a.cvChristmasThread() || a.hdcChristmasChat()
}

// cvIsSnowing is isSnowing.
func (a *App) cvIsSnowing() bool {
	return a.cvChristmasOnScreen() && a.cvXmas().effect
}

// cvXmasMusic plays the music in a Christmas thread unless muted, and
// pauses it otherwise.
func (a *App) cvXmasMusic() {
	x := a.cvXmas()
	want := a.cvChristmasOnScreen() && !x.muted && cvOnbMedia()
	if want && x.music == nil && !x.musicLoad {
		x.musicLoad = true
		go func() {
			p, err := cvMediaFile(cvXmasMusicURL)
			if err != nil {
				return
			}
			d, err := cvOpenAudio(p)
			if err != nil {
				return
			}
			pl := audio.NewPlayer(d).SetLoop(true).SetVolume(cvXmasMusicVolume)
			a.update(func() { x.music = pl; x.playing = false })
		}()
	}
	if x.music == nil || want == x.playing {
		return
	}
	x.playing = want
	if want {
		x.music.Play()
	} else {
		x.music.Pause()
	}
}

func (a *App) cvXmasToggleEffect() {
	x := a.cvXmas()
	x.effect = !x.effect
	cvLocalSet(cvXmasEffectKey, fmt.Sprint(x.effect))
}

func (a *App) cvXmasToggleMusic() {
	x := a.cvXmas()
	x.muted = !x.muted
	cvLocalSet(cvXmasMutedKey, fmt.Sprint(x.muted))
}

// ---- Snowfall ----

func cvNewFlake(f *cvFlake, w, h float32, randomY bool) {
	r := rand.Float32
	// More small flakes, fewer large ones.
	var radius float32
	if r() < 0.7 {
		radius = r()*2 + 1
	} else {
		radius = r()*3 + 2
	}
	y := -10 - r()*50
	if randomY {
		y = r() * h
	}
	*f = cvFlake{
		x:           r() * w,
		y:           y,
		radius:      radius,
		speed:       radius*0.4 + r()*0.5,
		wind:        r()*0.4 - 0.2,
		opacity:     r()*0.5 + 0.5,
		wobble:      r() * math.Pi * 2,
		wobbleSpeed: r()*0.03 + 0.01,
		drift:       r()*0.8 + 0.2,
	}
}

// cvSnowfall is Snowfall: a fixed, click-through canvas over the window
// (z-[200]) of falling flakes, stepped at 60 steps a second whatever the
// frame rate. Its flakes are in CSS pixels, as the canvas's.
func (a *App) cvSnowfall(c *ui.Context, p *theme.Palette) {
	x := a.cvXmas()
	if !a.cvIsSnowing() {
		x.nflakes, x.last = 0, time.Time{}
		return
	}
	ww, wh := c.Size()
	w, h := ww, wh
	n := cvFlakesLight
	if p.Dark {
		n = cvFlakesDark
	}
	if x.nflakes != n || x.dark != p.Dark {
		x.nflakes, x.dark = n, p.Dark
		for i := 0; i < n; i++ {
			cvNewFlake(&x.flakes[i], w, h, true)
		}
	}
	x.fw, x.fh = w, h
	now := c.Now()
	steps := float32(1)
	if !x.last.IsZero() {
		steps = min(float32(now.Sub(x.last).Seconds())*60, 6)
	}
	x.last = now
	x.step(steps)
	c.After(0)
	ui.Overlay(c, func() {
		ui.Box(c.Key("cv-snowfall")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Draw(x.drawSnow)
	})
}

func (x *cvChristmas) step(steps float32) {
	x.t += 0.016 * steps
	wind := float32(math.Sin(float64(x.t)*0.3)) * 0.3
	w, h := x.fw, x.fh
	for i := 0; i < x.nflakes; i++ {
		f := &x.flakes[i]
		f.y += f.speed * steps
		f.wobble += f.wobbleSpeed * steps
		f.x += (f.wind + wind + float32(math.Sin(float64(f.wobble)))*f.drift) * steps
		if f.y > h+10 {
			cvNewFlake(f, w, h, false)
		}
		if f.x > w+10 {
			f.x = -10
		}
		if f.x < -10 {
			f.x = w + 10
		}
	}
}

// paintSnow draws the flakes: radial gradients, white in the dark, and
// gray-blue under a soft shadow in the light.
func (x *cvChristmas) paintSnow(pt *ui.Painter, r ui.Rect) {
	for i := 0; i < x.nflakes; i++ {
		f := &x.flakes[i]
		cx, cy, rad := r.X+f.x, r.Y+f.y, f.radius
		box := ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}
		if x.dark {
			x.stops[0] = ui.GradientStop{Color: ui.RGBA(255, 255, 255, f.opacity), At: 0}
			x.stops[1] = ui.GradientStop{Color: ui.RGBA(255, 255, 255, f.opacity*0.8), At: 0.5}
			x.stops[2] = ui.GradientStop{Color: ui.RGBA(255, 255, 255, 0), At: 1}
		} else {
			// shadowBlur radius×2 (σ = radius), offset 0.5 down.
			in := rad * 0.35
			pt.Shadow(ui.Rect{X: box.X + in, Y: box.Y + in, W: box.W - 2*in, H: box.H - 2*in}, rad*0.65, 0, 0.5, rad*2, 0, ui.RGBA(80, 110, 150, 0.6*f.opacity))
			x.stops[0] = ui.GradientStop{Color: ui.RGBA(210, 225, 245, f.opacity), At: 0}
			x.stops[1] = ui.GradientStop{Color: ui.RGBA(225, 238, 252, f.opacity*0.85), At: 0.4}
			x.stops[2] = ui.GradientStop{Color: ui.RGBA(240, 248, 255, 0), At: 1}
		}
		pt.FillRadialGradient(box, ui.RadialGradient{Stops: x.stops[:], Radius: rad}, rad)
	}
}

// ---- SnowAccumulation ----

// cvSnowVariant is SnowAccumulation's variant.
type cvSnowVariant uint8

const (
	cvSnowHanging       cvSnowVariant = iota // hangs from the top, as from a roof
	cvSnowPiling                             // piles up from the bottom
	cvSnowPilingRounded                      // piles on top, draping down rounded corners
)

type cvSnowKey struct {
	key     string
	variant cvSnowVariant
}

// cvSnowAccum is one SnowAccumulation canvas: its bumps, kept while its
// size is, and the paths built from them.
type cvSnowAccum struct {
	variant    cvSnowVariant
	radius     float32
	scale      float32
	sparkles   bool
	w, h       float32 // CSS px
	bumps      []float32
	shadow     ui.Path
	body       ui.Path
	drapes     ui.Path
	dots       ui.Path
	shadowGrad ui.LinearGradient
	bodyGrad   ui.LinearGradient
	shadowStop [2]ui.GradientStop
	bodyStop   [4]ui.GradientStop
	dark       bool
	built      bool
	sparkAt    time.Time
	draw       func(*ui.Painter, ui.Rect)
	local      func()
	under      func()
	pt         *ui.Painter
}

// cvSnowAccumulation is SnowAccumulation: the caller places it in a box
// whose size the canvas takes (absolute inset-0, click-through, z 50), as
// PersistentSidebar's (piling-rounded, heightScale .55, no sparkles) and
// the composer's (piling-rounded, radius 12). It draws nothing unless it
// is snowing. key tells the window's several apart.
func (a *App) cvSnowAccumulation(c *ui.Context, p *theme.Palette, key string, variant cvSnowVariant, borderRadius, heightScale float32, sparkles bool) ui.Element {
	el := ui.Box(c.Key("cv-snow-" + key)).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough()
	if !a.cvIsSnowing() {
		return el
	}
	x := a.cvXmas()
	k := cvSnowKey{key, variant}
	s := x.accum[k]
	if s == nil {
		s = &cvSnowAccum{}
		s.draw, s.local, s.under = s.paint, s.paintLocal, s.paintUnder
		x.accum[k] = s
	}
	if s.variant != variant || s.radius != borderRadius || s.scale != heightScale || s.sparkles != sparkles || s.dark != p.Dark {
		s.variant, s.radius, s.scale, s.sparkles, s.dark = variant, borderRadius, heightScale, sparkles, p.Dark
		s.built = false
	}
	// "Redraw occasionally for sparkle animation": every 2s.
	if sparkles {
		now := c.Now()
		if s.sparkAt.IsZero() || now.Sub(s.sparkAt) >= 2*time.Second {
			s.sparkAt = now
			s.built = false
		}
		c.After(s.sparkAt.Add(2 * time.Second).Sub(now))
	}
	return el.Draw(s.draw)
}

func (s *cvSnowAccum) paint(pt *ui.Painter, r ui.Rect) {
	w, h := r.W, r.H
	if w <= 0 || h <= 0 {
		return
	}
	if w != s.w || h != s.h {
		s.w, s.h = w, h
		s.bumps = s.bumps[:0] // reset bumps on resize
		s.built = false
	}
	if !s.built {
		s.build()
	}
	s.pt = pt
	pt.Transform(ui.Translation(r.X, r.Y), 0, 0, s.local)
	s.pt = nil
}

// paintLocal draws the snow at the canvas's origin.
func (s *cvSnowAccum) paintLocal() {
	pt := s.pt
	// The canvas's drop-shadow(0 1px 1px rgba(180,200,220,.25)): the
	// snow's outline, a pixel down, under it.
	pt.Transform(ui.Translation(0, 1), 0, 0, s.under)
	pt.FillPathGradient(&s.shadow, s.shadowGrad)
	pt.FillPathGradient(&s.body, s.bodyGrad)
	if s.variant == cvSnowPilingRounded {
		pt.FillPathGradient(&s.drapes, s.bodyGrad)
	}
	if s.sparkles {
		pt.FillPath(&s.dots, ui.RGBA(255, 255, 255, 0.9))
	}
}

func (s *cvSnowAccum) paintUnder() {
	s.pt.FillPath(&s.body, ui.RGBA(180, 200, 220, 0.25))
}

func cvRGBA(r, g, b uint8, a float32) ui.Color { return ui.RGBA(r, g, b, a) }

// build lays the snow's paths out in DIPs from the TSX's CSS pixels.
func (s *cvSnowAccum) build() {
	s.built = true
	width, height := s.w, s.h
	segments := int(math.Ceil(float64(width / 10)))
	if len(s.bumps) != segments+1 {
		s.bumps = s.bumps[:0]
		for i := 0; i <= segments; i++ {
			fi := float64(i)
			n := math.Sin(fi*0.5)*2.5 + math.Sin(fi*1.2)*1.5 + math.Sin(fi*2.3)*0.8 + rand.Float64()*1.5
			s.bumps = append(s.bumps, float32(n))
		}
	}
	if s.dark {
		s.bodyStop = [4]ui.GradientStop{{Color: cvRGBA(255, 255, 255, 0.98), At: 0}, {Color: cvRGBA(250, 252, 255, 0.95), At: 0.3}, {Color: cvRGBA(240, 245, 250, 0.92), At: 0.7}, {Color: cvRGBA(230, 238, 245, 0.88), At: 1}}
	} else {
		s.bodyStop = [4]ui.GradientStop{{Color: cvRGBA(235, 245, 255, 0.98), At: 0}, {Color: cvRGBA(220, 235, 250, 0.95), At: 0.3}, {Color: cvRGBA(200, 220, 240, 0.92), At: 0.7}, {Color: cvRGBA(180, 205, 230, 0.88), At: 1}}
	}
	s.bodyGrad = ui.LinearGradient{Angle: 180, Stops: s.bodyStop[:]}
	s.shadowGrad = ui.LinearGradient{Angle: 180, Stops: s.shadowStop[:]}
	sh, bd, dr, dots := s.shadow.Reset(), s.body.Reset(), s.drapes.Reset(), s.dots.Reset()
	seg := width / float32(segments)
	rnd := rand.Float32
	switch s.variant {
	case cvSnowHanging:
		if s.dark {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(220, 230, 245, 0.5), At: 0}, {Color: cvRGBA(200, 215, 235, 0.3), At: 1}}
		} else {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(160, 180, 210, 0.7), At: 0}, {Color: cvRGBA(140, 165, 200, 0.5), At: 1}}
		}
		for layer, pth := range [2]*ui.Path{sh, bd} {
			base, k := float32(7), float32(1.15)
			if layer == 1 {
				base, k = 6, 1
			}
			pth.MoveTo(0, 0).LineTo(0, base)
			for i := 0; i <= segments; i++ {
				x, y := float32(i)*seg, base+s.bumps[i]*k
				if i == 0 {
					pth.LineTo(x, y)
				} else {
					pth.QuadTo((x - seg/2), (y + 1), x, y)
				}
			}
			pth.LineTo(width, 0).Close()
		}
		if s.sparkles {
			for i := 0; i < 12; i++ {
				cx := float32(i)*width/12 + rnd()*(width/12)
				dots.Circle(cx, (rnd()*5 + 2), (rnd()*1.2 + 0.4))
			}
		}
	case cvSnowPiling:
		base := height - 6
		if s.dark {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(210, 225, 240, 0.4), At: 0}, {Color: cvRGBA(225, 238, 250, 0.5), At: 1}}
		} else {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(150, 175, 200, 0.6), At: 0}, {Color: cvRGBA(170, 195, 220, 0.7), At: 1}}
		}
		for layer, pth := range [2]*ui.Path{sh, bd} {
			b, k := base-1, float32(1.15)
			if layer == 1 {
				b, k = base, 1
			}
			pth.MoveTo(0, height).LineTo(0, b)
			for i := 0; i <= segments; i++ {
				x, y := float32(i)*seg, b-s.bumps[i]*k
				if i == 0 {
					pth.LineTo(x, y)
				} else {
					pth.QuadTo((x - seg/2), (y - 1), x, y)
				}
			}
			pth.LineTo(width, height).Close()
		}
		if s.sparkles {
			for i := 0; i < 12; i++ {
				cx := float32(i)*width/12 + rnd()*(width/12)
				dots.Circle(cx, (height - rnd()*5 - 2), (rnd()*1.2 + 0.4))
			}
		}
	case cvSnowPilingRounded:
		// The canvas reaches 4px past the input on each side and 14px
		// above its top.
		left, right, top := float32(4), width-4, float32(14)
		edge := 2 * s.scale
		if s.dark {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(215, 228, 242, 0.6), At: 0}, {Color: cvRGBA(230, 240, 250, 0.3), At: 1}}
		} else {
			s.shadowStop = [2]ui.GradientStop{{Color: cvRGBA(150, 175, 205, 0.75), At: 0}, {Color: cvRGBA(170, 195, 220, 0.5), At: 1}}
		}
		span := (right - left) / float32(segments)
		for layer, pth := range [2]*ui.Path{sh, bd} {
			bottom, k, baseH, lift := top+1, float32(0.7), 11*s.scale, float32(1)
			if layer == 1 {
				bottom, k, baseH, lift = top, 0.6, 10*s.scale, 0
			}
			pth.MoveTo((left-1), bottom).LineTo((left - 1), (top - edge))
			for i := 1; i < segments; i++ {
				t := float32(i) / float32(segments)
				x := left + t*(right-left)
				taper := 0.5 + 0.5*float32(math.Sin(float64(t)*math.Pi))
				y := top - (baseH*taper + s.bumps[i]*k*s.scale*taper) + lift
				cy := y
				if i > 2 && i < segments-2 {
					cy = y - 0.5*taper*s.scale
				}
				pth.QuadTo((x - span/2), cy, x, y)
			}
			pth.LineTo((right+1), (top-edge)).LineTo((right + 1), bottom).Close()
		}
		// The shadow layer's gradient runs 0 → inputTop, not the canvas.
		if height > 0 {
			f := top / height
			s.shadowGrad.Stops = nil
			s.shadowGrad.From, s.shadowGrad.To = s.shadowStop[0].Color, s.shadowStop[1].Color
			s.shadowGrad.Start, s.shadowGrad.End = 0, min(f, 1)
		}
		// The corner drapes: 2px of snow down the outside of each corner,
		// then the arc back up to the top edge.
		br := s.radius
		cvArc(dr.MoveTo(left, top).LineTo((left-2), top).LineTo((left-2), (top+br)).LineTo(left, (top+br)),
			(left + br), (top + br), br, math.Pi, 1.5*math.Pi).Close()
		cvArc(dr.MoveTo(right, top).LineTo((right+2), top).LineTo((right+2), (top+br)).LineTo(right, (top+br)),
			(right - br), (top + br), br, 0, -0.5*math.Pi).Close()
		if s.sparkles {
			for i := 0; i < 12; i++ {
				cx := left + float32(i)*(right-left)/12 + rnd()*((right-left)/12)
				dots.Circle(cx, 6+rnd()*6, rnd()*1.2+0.4)
			}
		}
	}
	if s.variant == cvSnowHanging {
		// createLinearGradient(0, 0, 0, 16).
		if height > 0 {
			s.shadowGrad.Stops = nil
			s.shadowGrad.From, s.shadowGrad.To = s.shadowStop[0].Color, s.shadowStop[1].Color
			s.shadowGrad.Start, s.shadowGrad.End = 0, min(16/height, 1)
		}
	}
}

// cvArc adds an arc of radius r about (cx, cy) from angle a0 to a1 (canvas
// angles: clockwise from +x), as line segments, to pth.
func cvArc(pth *ui.Path, cx, cy, r float32, a0, a1 float64) *ui.Path {
	const n = 12
	for i := 1; i <= n; i++ {
		a := a0 + (a1-a0)*float64(i)/n
		pth.LineTo(cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
	}
	return pth
}

// ---- ChristmasControl ----

var (
	cvXmasStocking   = ui.MustParseSVG([]byte(cvStockingSVG()))
	cvXmasStockingSh = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="48" viewBox="0 0 160 48"><g fill="#000"><path d="` + cvStockingPath + `"/><rect x="2" y="4" width="20" height="28" rx="4" ry="4"/><ellipse cx="22" cy="10" rx="4" ry="5"/><ellipse cx="23" cy="18" rx="4" ry="5"/><ellipse cx="22" cy="26" rx="4" ry="5"/></g></svg>`))
	cvXmasSnowIcon   = lucideStroke(`<path d="M12 2v20M2 12h20M6 6l12 12M18 6L6 18" stroke-linecap="round"/>`, "2.5")
	cvXmasSoundIcon  = lucideStroke(`<path d="M11 5L6 9H2v6h4l5 4V5z" stroke-linecap="round" stroke-linejoin="round"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07" stroke-linecap="round"/>`, "2.5")
	cvXmasMutedIcon  = lucideStroke(`<path d="M11 5L6 9H2v6h4l5 4V5z" stroke-linecap="round" stroke-linejoin="round"/><line x1="22" y1="9" x2="16" y2="15" stroke-linecap="round"/><line x1="16" y1="9" x2="22" y2="15" stroke-linecap="round"/>`, "2.5")
)

const cvStockingPath = "M24 4 L128 4 Q136 4 140 10 L152 28 Q156 34 152 38 L144 42 Q138 44 132 40 L126 36 Q122 32 116 32 L24 32 Q18 32 18 26 L18 10 Q18 4 24 4 Z"

// cvKnit lays the 6×8 knit-stitch pattern out over x0..x1, y0..y1 in
// tiles from the origin, as patternUnits="userSpaceOnUse" does (MyGo's
// SVG has no patterns).
func cvKnit(b *strings.Builder, x0, y0, x1, y1 float64, dark, light string) {
	stitch := func(ox, oy float64, d string, color, w string) {
		fmt.Fprintf(b, `<path transform="translate(%g %g)" d="%s" stroke="%s" stroke-width="%s" fill="none" stroke-linecap="round"/>`, ox, oy, d, color, w)
	}
	for ty := math.Floor(y0/8) * 8; ty < y1; ty += 8 {
		for tx := math.Floor(x0/6) * 6; tx < x1; tx += 6 {
			stitch(tx, ty, "M0.5 2 Q1.5 0.5 3 2 Q4.5 0.5 5.5 2", dark, "1.8")
			stitch(tx, ty, "M0.5 2 Q1.5 3.5 3 2 Q4.5 3.5 5.5 2", light, "0.8")
			stitch(tx, ty, "M-2.5 6 Q-1.5 4.5 0 6 Q1.5 4.5 2.5 6", dark, "1.8")
			stitch(tx, ty, "M-2.5 6 Q-1.5 7.5 0 6 Q1.5 7.5 2.5 6", light, "0.8")
			stitch(tx, ty, "M3.5 6 Q4.5 4.5 6 6 Q7.5 4.5 8.5 6", dark, "1.8")
			stitch(tx, ty, "M3.5 6 Q4.5 7.5 6 6 Q7.5 7.5 8.5 6", light, "0.8")
		}
	}
}

// cvStockingSVG is ChristmasControl's stocking, its knit patterns
// expanded into tiles under clip paths.
func cvStockingSVG() string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="48" viewBox="0 0 160 48"><defs>`)
	b.WriteString(`<linearGradient id="xr" x1="0%" y1="0%" x2="0%" y2="100%"><stop offset="0%" stop-color="#ef4444"/><stop offset="50%" stop-color="#dc2626"/><stop offset="100%" stop-color="#b91c1c"/></linearGradient>`)
	b.WriteString(`<linearGradient id="xg" x1="0%" y1="0%" x2="0%" y2="100%"><stop offset="0%" stop-color="#22c55e"/><stop offset="50%" stop-color="#16a34a"/><stop offset="100%" stop-color="#15803d"/></linearGradient>`)
	b.WriteString(`<linearGradient id="xc" x1="0%" y1="0%" x2="100%" y2="0%"><stop offset="0%" stop-color="#fafafa"/><stop offset="50%" stop-color="#f5f5f5"/><stop offset="100%" stop-color="#e5e5e5"/></linearGradient>`)
	b.WriteString(`<clipPath id="xb"><path d="` + cvStockingPath + `"/></clipPath>`)
	b.WriteString(`<clipPath id="xg1"><rect x="18" y="2" width="140" height="46"/></clipPath>`)
	b.WriteString(`<clipPath id="xr1"><rect x="18" y="2" width="22" height="32"/></clipPath>`)
	b.WriteString(`</defs>`)
	b.WriteString(`<path d="` + cvStockingPath + `" fill="url(#xr)"/>`)
	b.WriteString(`<g clip-path="url(#xb)">`)
	b.WriteString(`<rect x="18" y="2" width="140" height="46" fill="url(#xg)"/>`)
	b.WriteString(`<g clip-path="url(#xg1)">`)
	cvKnit(&b, 18, 2, 158, 48, "#0f6f2f", "#4ade80")
	b.WriteString(`</g><rect x="18" y="2" width="22" height="32" fill="url(#xr)"/><g clip-path="url(#xr1)">`)
	cvKnit(&b, 18, 2, 40, 34, "#c41e1e", "#f87171")
	b.WriteString(`</g></g>`)
	b.WriteString(`<path d="` + cvStockingPath + `" fill="none" stroke="rgba(0,0,0,0.1)" stroke-width="0.5"/>`)
	b.WriteString(`<rect x="2" y="4" width="20" height="28" rx="4" ry="4" fill="url(#xc)"/>`)
	b.WriteString(`<rect x="2" y="4" width="20" height="28" rx="4" ry="4" fill="none" stroke="rgba(0,0,0,0.08)" stroke-width="0.5"/>`)
	b.WriteString(`<ellipse cx="22" cy="10" rx="4" ry="5" fill="#fafafa"/><ellipse cx="23" cy="18" rx="4" ry="5" fill="#f8f8f8"/><ellipse cx="22" cy="26" rx="4" ry="5" fill="#fafafa"/>`)
	b.WriteString(`<circle cx="8" cy="12" r="0.8" fill="rgba(0,0,0,0.04)"/><circle cx="13" cy="10" r="0.6" fill="rgba(0,0,0,0.03)"/><circle cx="9" cy="18" r="0.7" fill="rgba(0,0,0,0.04)"/><circle cx="14" cy="17" r="0.6" fill="rgba(0,0,0,0.03)"/><circle cx="8" cy="24" r="0.6" fill="rgba(0,0,0,0.04)"/><circle cx="13" cy="23" r="0.7" fill="rgba(0,0,0,0.03)"/>`)
	b.WriteString(`<ellipse cx="10" cy="15" rx="2.2" ry="1.6" fill="#15803d" transform="rotate(-20 10 15)"/><ellipse cx="12" cy="16" rx="2.2" ry="1.6" fill="#16a34a" transform="rotate(20 12 16)"/>`)
	b.WriteString(`<circle cx="11" cy="18" r="1.5" fill="#dc2626"/><circle cx="11" cy="18" r="0.9" fill="#ef4444"/><ellipse cx="11" cy="17.7" rx="0.4" ry="0.25" fill="rgba(255,255,255,0.4)"/>`)
	b.WriteString(`</svg>`)
	return b.String()
}

// cvChristmasSplit splits an assistant text part at the marker, as
// renderTextWithChristmasControl does: a ChristmasControl goes between
// each two pieces. Text without the marker is one piece.
func cvChristmasSplit(text string) []string {
	if !strings.Contains(text, cvXmasMarker) {
		return []string{text}
	}
	return strings.Split(text, cvXmasMarker)
}

type (
	cvXmasFxKey  struct{}
	cvXmasMusKey struct{}
)

// cvChristmasControl is ChristmasControl, shown 150ms after it first is
// (DelayedChristmasControl, which lets the streaming markdown settle): a
// knitted stocking (160×48 CSS px, inline-flex my-2) saying "Merry
// Christmas", with the snow and music toggles in it. key names the
// marker: the message id and the piece's index.
func (a *App) cvChristmasControl(c *ui.Context, key string) {
	x := a.cvXmas()
	now := c.Now()
	seen, ok := x.controlSeen[key]
	if !ok {
		seen = now
		x.controlSeen[key] = now
	}
	if at := seen.Add(150 * time.Millisecond); now.Before(at) {
		c.After(at.Sub(now))
		return
	}
	const k = 1 // inline px
	ui.Row(c.Key("cv-xmas-" + key)).AlignItems(ui.Center).MarginY(6.5).Children(func() {
		ui.Box(c).Width(160 * k).Height(48 * k).Children(func() {
			// filter: drop-shadow(0 2px 4px rgba(0,0,0,.15)).
			ui.Image(c, cvXmasStockingSh).Absolute().Left(0).Top(2 * k).Width(160 * k).Height(48 * k).Opacity(0.15).Blur(2 * k).PassThrough()
			ui.Image(c, cvXmasStocking).Absolute().Left(0).Top(0).Width(160 * k).Height(48 * k)
			ui.Row(c).Absolute().Left(46 * k).Top(4 * k).Width(62 * k).Height(26 * k).AlignItems(ui.Center).Children(func() {
				// drop-shadow-md, filter: drop-shadow(0 3px 3px rgb(0 0 0/.12)):
				// a blurred copy of the text 3px down, under it (the 25 tall text sits
				// 0.5 down in its 26 tall row).
				ui.Column(c).Absolute().Left(0).Top(0.5 + 3*k).Blur(1.5 * k).PassThrough().Children(func() {
					for _, s := range [2]string{"Merry", "Christmas"} {
						ui.Text(c, s).FontSize(10 * k).LineHeight(1.25).FontWeight(600).Italic().TextColor(ui.RGBA(0, 0, 0, 0.12))
					}
				})
				ui.Column(c).Children(func() {
					for _, s := range [2]string{"Merry", "Christmas"} {
						ui.Text(c, s).FontSize(10 * k).LineHeight(1.25).FontWeight(600).Italic().TextColor(ui.RGBA(255, 255, 255, 1))
					}
				})
			})
			ui.Row(c).Absolute().Left(102 * k).Top(8 * k).Height(18 * k).AlignItems(ui.Center).Gap(2 * cvRem).Children(func() {
				fxTitle := "Enable snow effect"
				if x.effect {
					fxTitle = "Disable snow effect"
				}
				if cvXmasToggle(c, "fx", cvXmasSnowIcon, fxTitle, x.effect, cvXmasFxKey{}) {
					a.cvXmasToggleEffect()
				}
				icon, title := cvXmasSoundIcon, "Mute Christmas music"
				if x.muted {
					icon, title = cvXmasMutedIcon, "Play Christmas music"
				}
				if cvXmasToggle(c, "music", icon, title, !x.muted, cvXmasMusKey{}) {
					a.cvXmasToggleMusic()
				}
			})
		})
	})
}

// cvXmasToggle is one of the stocking's p-0.5 rounded buttons: white when
// on, white/40 when off, a little dimmer or brighter on hover.
func cvXmasToggle(c *ui.Context, key string, icon *ui.SVG, title string, on bool, fadeKey any) bool {
	const k = cvRem
	b := ui.ButtonBase(c.Key("cv-xmas-" + key)).Padding(2 * k).Radius(4 * k).Label(title).Tooltip(title)
	al := float32(1)
	switch h := b.Hovered(); {
	case on && h:
		al = 0.8
	case !on && h:
		al = 0.6
	case !on:
		al = 0.4
	}
	al = fadeValue(b, fadeKey, al, hoverDuration)
	clicked := b.Clicked()
	b.Children(func() {
		// The icon's drop-shadow-md: a blurred copy 3px down, as dim as it.
		ui.Icon(c, icon).Size(14*k, 14*k).Absolute().Left(2 * k).Top(2*k + 3).Blur(1.5).PassThrough().TextColor(ui.RGBA(0, 0, 0, 0.12*al))
		ui.Icon(c, icon).Size(14*k, 14*k).TextColor(ui.RGBA(255, 255, 255, al))
	})
	return clicked
}
