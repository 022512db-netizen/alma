package app

// The sidebar's torch, Magpie's navlamp (internal/gui/assets/navlamp.js and
// app.css, span.lit): the row under the pointer is lit as by a torch,
// brightest where it points, the rest of that row a step up from the
// others, which keep their own ink; the open row takes none. The light
// follows the pointer with a little lag and fades out as it moves on.
//
// Magpie paints the word with radial-gradient(36px 400px at --lx 50%,
// hot 0 12%, mix(hot 45%, far) 45%, far 100%) clipped to its glyphs, hot
// being the row's ink taken to the bright end by how lit the row is (--si)
// and far 15% of that way. Titles apply the horizontal stops directly via
// TextLinearGradient so the light falls through mask glyphs while color
// glyphs such as emoji keep their own colors (and without an offscreen
// effect layer); monochrome icons use ColorEffect so low-alpha marks lift
// to the same bright ink.
//
// It costs nothing while the pointer is elsewhere: a row asks for the
// pointer only to learn it is over it, and frames run only while a light
// moves or fades. Under reduced motion there is none.

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const sbLampSrc = `package main

var X float
var Hot vec4
var Mid vec4
var Far vec4
var Ink float

func ColorEffect(pos vec2, color vec4) vec4 {
	d := abs(pos.x-X) / 36.0
	c := Far
	if d <= 0.12 {
		c = Hot
	} else if d <= 0.45 {
		c = mix(Hot, Mid, (d-0.12)/0.33)
	} else if d < 1.0 {
		c = mix(Mid, Far, (d-0.45)/0.55)
	}
	return vec4(c.rgb*c.a, c.a) * min(color.a/Ink, 1.0)
}
`

var sbLampShader = sync.OnceValue(func() *shader.Shader { return shader.MustCompile(sbLampSrc) })

// sbLampSt is one row's light: how lit it is (0–1), where the light is in
// window DIPs, and when it was last moved.
type sbLampSt struct {
	si, x float32
	at    time.Time
}

var (
	sbLampsMu sync.Mutex
	sbLamps   = map[*App]map[string]*sbLampSt{}
)

// sbLit is a row's light this frame: where it is in window DIPs and how
// lit the row is. A nil one lights nothing.
type sbLit struct {
	p     *theme.Palette
	x, si float32
}

func (l *sbLit) colors(lo ui.Color) (hot, mid, far ui.Color) {
	if oklabChroma(lo) > .02 {
		// A coloured icon (the amber star, the violet merge) takes the
		// light in its lightness and keeps its hue, rather than turning
		// the grey of the titles.
		return sbLampHueColors(l.p, lo, l.si)
	}
	return sbLampColors(l.p, lo, l.si)
}

// light paints el (an icon and whatever its box holds) with the torch,
// from its own ink lo: every part of the row takes the same light by where
// it sits under it, as the word does.
func (l *sbLit) light(el ui.Element, lo ui.Color) {
	if l == nil {
		return
	}
	b := el.Bounds()
	if b.W <= 0 {
		return // laid out next frame
	}
	hot, mid, far := l.colors(lo)
	// Each pixel's alpha holds lo's own (a grey mark at 40%): the shader
	// takes it out, so the light reaches past it as it does on an opaque
	// title, rather than stopping at the ink's 40%.
	ink := max(float32(lo.A)/255, 1./255)
	// The icon is drawn for the shader once (Cache): the light moves over
	// it, and at rest nothing is drawn (postmortem 429).
	el.Cache().Effect(sbLampShader().Effect(shader.Options{Uniforms: map[string]any{
		"X": l.x - b.X, "Hot": hot, "Mid": mid, "Far": far, "Ink": ink,
	}}))
}

// lightText paints a text element el with the torch gradient via native
// glyph stops so mask glyphs take the light while color glyphs (emoji)
// keep their own colors.
func (l *sbLit) lightText(el ui.Element, lo ui.Color) {
	if l == nil {
		return
	}
	b := el.Bounds()
	if b.W <= 0 {
		return // laid out next frame
	}
	hot, mid, far := l.colors(lo)
	lx := l.x - b.X
	at := func(dx float32) float32 { return (lx + dx) / b.W }
	el.TextLinearGradient(ui.LinearGradient{
		Angle: 90,
		Stops: []ui.GradientStop{
			{Color: far, At: at(-36)},
			{Color: mid, At: at(-16.2)},
			{Color: hot, At: at(-4.32)},
			{Color: hot, At: at(4.32)},
			{Color: mid, At: at(16.2)},
			{Color: far, At: at(36)},
		},
	})
}

// sbInk is an icon of a lit row and its own ink.
type sbInk struct {
	el ui.Element
	lo ui.Color
}

// lightAll lights each of marks from its own ink.
func (l *sbLit) lightAll(marks ...sbInk) {
	if l == nil {
		return
	}
	for _, m := range marks {
		if m.el != (ui.Element{}) {
			l.light(m.el, m.lo)
		}
	}
}

// sbLamp lights the title text of the sidebar row row (id), whose ink is
// lo when the pointer is elsewhere; the open row (active) is never lit.
// The row's light is returned for its icons (sbLit.light).
func (a *App) sbLamp(c *ui.Context, p *theme.Palette, row, text ui.Element, id string, lo ui.Color, active bool) *sbLit {
	l := a.sbLampRow(c, p, row, id, active)
	if s := m1Titles[id]; s != nil && s.phase != m1TitleIdle {
		return l // m1_title.go: its shimmer or caret has the title
	}
	l.lightText(text, lo)
	return l
}

// sbLampRow moves the light over the sidebar row row (id) and returns it,
// nil while the row is dark; the open row (active) is never lit.
func (a *App) sbLampRow(c *ui.Context, p *theme.Palette, row ui.Element, id string, active bool) *sbLit {
	if !a.sbLampOn(c) {
		return nil
	}
	px, _, over := row.PointerPosition()
	over = over && !active
	sbLampsMu.Lock()
	defer sbLampsMu.Unlock()
	m := sbLamps[a]
	st := m[id]
	if !over && st == nil {
		return nil
	}
	rb := row.Bounds()
	if rb.W <= 0 {
		return nil // laid out next frame
	}
	now := c.Now()
	tx := px + rb.X
	if st == nil {
		if m == nil {
			m = map[string]*sbLampSt{}
			sbLamps[a] = m
		}
		st = &sbLampSt{x: tx, at: now}
		m[id] = st
	}
	// navlamp steps 0.22 of the way a frame towards the pointer and a
	// lit row, 0.1 towards dark: the same at any frame rate.
	dt := min(max(float32(now.Sub(st.at).Seconds()), 0), .1)
	st.at = now
	step := func(rate float32) float32 { return 1 - float32(math.Pow(float64(1-rate), float64(dt*60))) }
	busy := false
	to := float32(0)
	if over {
		to = 1
		st.x += (tx - st.x) * step(.22)
		busy = abs32f(tx-st.x) > .3
	}
	rate := float32(.1)
	if to > st.si {
		rate = .22
	}
	st.si += (to - st.si) * step(rate)
	if abs32f(to-st.si) > .002 {
		busy = true
	} else {
		st.si = to
	}
	if !over && st.si < .01 {
		delete(m, id)
		return nil
	}
	if busy {
		c.LoopFrame()
	}
	return &sbLit{p: p, x: st.x, si: st.si}
}

// sbLampColors are the gradient's stops for a row of ink lo lit si: hot
// is lo taken si of the way to the bright end (the foreground a step past
// itself, to white in dark, to black in light), far 15% of the way to the
// foreground, mid hot 45% over far, as color-mix in oklab mixes them.
func sbLampColors(p *theme.Palette, lo ui.Color, si float32) (hot, mid, far ui.Color) {
	end := ui.RGB(0, 0, 0)
	if p.Dark {
		end = ui.RGB(255, 255, 255)
	}
	hi := oklabMix(p.Foreground, end, .5)
	hot = oklabMix(lo, hi, si)
	far = oklabMix(lo, p.Foreground, .15*si)
	mid = oklabMix(far, hot, .45)
	return
}

// sbLampHueColors are sbLampColors for a coloured ink (the amber star, the
// violet merge): lit, it goes to its own colour at full strength, a fifth
// of the way to the bright end, rather than to the grey of the titles.
func sbLampHueColors(p *theme.Palette, lo ui.Color, si float32) (hot, mid, far ui.Color) {
	end := ui.RGB(0, 0, 0)
	if p.Dark {
		end = ui.RGB(255, 255, 255)
	}
	full := lo
	full.A = 255
	hot = oklabMix(lo, oklabWithHue(oklabMix(full, end, .2), full), si)
	far = oklabMix(lo, full, .15*si)
	mid = oklabMix(far, hot, .45)
	return
}

// oklabWithHue is c's lightness and opacity with hue's a and b.
func oklabWithHue(c, hue ui.Color) ui.Color {
	l, _, _ := srgbToOklab(c)
	_, a, b := srgbToOklab(hue)
	out := oklabToSrgb(l, a, b)
	out.A = c.A
	return out
}

// oklabChroma is how coloured c is: 0 for a grey.
func oklabChroma(c ui.Color) float64 {
	_, a, b := srgbToOklab(c)
	return math.Hypot(a, b)
}

// oklabMix is color-mix(in oklab, a (1-t), b t).
func oklabMix(a, b ui.Color, t float32) ui.Color {
	t = min(max(t, 0), 1)
	la, aa, ba := srgbToOklab(a)
	lb, ab, bb := srgbToOklab(b)
	tt := float64(t)
	out := oklabToSrgb(la+(lb-la)*tt, aa+(ab-aa)*tt, ba+(bb-ba)*tt)
	out.A = uint8(float32(a.A)*(1-t) + float32(b.A)*t + .5)
	return out
}

func srgbLinear(v uint8) float64 {
	c := float64(v) / 255
	if c <= .04045 {
		return c / 12.92
	}
	return math.Pow((c+.055)/1.055, 2.4)
}

func linearSrgb(c float64) uint8 {
	if c <= .0031308 {
		c *= 12.92
	} else {
		c = 1.055*math.Pow(c, 1/2.4) - .055
	}
	return uint8(min(max(c, 0), 1)*255 + .5)
}

func srgbToOklab(c ui.Color) (L, A, B float64) {
	r, g, b := srgbLinear(c.R), srgbLinear(c.G), srgbLinear(c.B)
	l := math.Cbrt(.4122214708*r + .5363325363*g + .0514459929*b)
	m := math.Cbrt(.2119034982*r + .6806995451*g + .1073969566*b)
	s := math.Cbrt(.0883024619*r + .2817188376*g + .6299787005*b)
	return .2104542553*l + .7936177850*m - .0040720468*s,
		1.9779984951*l - 2.4285922050*m + .4505937099*s,
		.0259040371*l + .7827717662*m - .8086757660*s
}

func oklabToSrgb(L, A, B float64) ui.Color {
	l := L + .3963377774*A + .2158037573*B
	m := L - .1055613458*A - .0638541728*B
	s := L - .0894841775*A - 1.2914855480*B
	l, m, s = l*l*l, m*m*m, s*s*s
	return ui.RGB(
		linearSrgb(4.0767416621*l-3.3077115913*m+.2309699292*s),
		linearSrgb(-1.2684380046*l+2.6097574011*m-.3413193965*s),
		linearSrgb(-.0041960863*l-.7034186147*m+1.7076147010*s),
	)
}

// sbLampOn is whether the sidebar's titles take the torch: not under
// reduced motion, a redacted capture or the retro look. While it is on, a
// row's plain hover ink stands down for it, as navlamp's does.
func (a *App) sbLampOn(c *ui.Context) bool {
	return !c.Preferences().ReduceMotion && !a.gwcRedacting() && !w3On()
}
