package app

// ImageGenerationPlaceholder: while a thread's turn generates an image
// (image_generating), the chat's typing indicator gives way to Codex's
// dot field, a 280px rounded square whose fine dot grid is lit by two
// soft fields drifting diagonally in opposite directions, breathing in
// opacity and masked off at two corners. It clears when that thread's
// turn completes (thread_generating false, not a reset) or fails.

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	w6DotSpacing = 6 * .8125   // SPACING_BASE / dpr 2, in DIPs
	w6DotRadius  = .55 * .8125 // MIN_DOT_RADIUS (6·0.5·0.16 is less)
	w6DotBox     = 280 * .8125 // w-[280px]
	w6DotCorner  = 24 * .8125  // rounded-3xl
	w6DotBreathe = 1750 * time.Millisecond
)

// w6DotField is one mount's randomized motion (runDotField's durations,
// phases and bounds), in seconds.
type w6DotField struct {
	start              time.Time
	dur, phase         [6]float64 // x1 y1 x2 y2 size1 size2
	x1s, x1e, y1s, y1e float64
	x2s, x2e, y2s, y2e float64
	s1s, s1e, s2s, s2e float64
	fg                 ui.Color
}

var (
	w6ImageGen = map[*App]string{}        // imageGeneratingThreadId
	w6Fields   = map[string]*w6DotField{} // by thread, while shown
)

// w6OnEvent tracks imageGeneratingThreadId from /ws/threads.
func (a *App) w6OnEvent(ev api.Event) {
	switch ev.Type {
	case "image_generating":
		if id := ev.ThreadID(); id != "" {
			w6ImageGen[a] = id
		}
	case "thread_generating":
		var d struct {
			ID           string `json:"id"`
			IsGenerating bool   `json:"isGenerating"`
			Reason       string `json:"reason"`
		}
		if json.Unmarshal(ev.Data, &d) == nil && !d.IsGenerating && d.Reason != "reset" && w6ImageGen[a] == d.ID {
			delete(w6ImageGen, a)
		}
	case "generation_error":
		var d struct {
			ThreadID string `json:"threadId"`
		}
		if json.Unmarshal(ev.Data, &d) == nil && d.ThreadID != "" && w6ImageGen[a] == d.ThreadID {
			delete(w6ImageGen, a)
		}
	}
}

// w6ImageGenPlaceholder draws the placeholder in place of the typing
// indicator when ts is the image-generating thread; false draws nothing.
func (a *App) w6ImageGenPlaceholder(c *ui.Context, p *theme.Palette, ts *threadState) bool {
	id := w6ImageGen[a]
	if id == "" || ts == nil || id != ts.id {
		return false
	}
	f := w6Fields[id]
	if f == nil {
		clear(w6Fields)
		f = w6NewDotField()
		w6Fields[id] = f
	}
	f.fg = p.Foreground
	tick := time.Second / 30 // FRAME_INTERVAL
	if !d1Active(c) {
		tick = time.Second / d1ClockInactiveFPS
	}
	ui.Row(c.Key("w6-imagegen")).Padding(6.5, 13, 6.5, 32.5).Justify(ui.Start).Children(func() {
		ui.Box(c).Width(w6DotBox).Height(w6DotBox).Radius(w6DotCorner).Background(p.Muted.Alpha(.4)).Clip().Label("Generating image").
			Draw(func(pt *ui.Painter, r ui.Rect) { f.draw(pt, r, tick) })
	})
	return true
}

func w6NewDotField() *w6DotField {
	rnd := func(a, b float64) float64 { return a + rand.Float64()*(b-a) }
	f := &w6DotField{}
	for i, base := range [6]float64{4.5, 6.33, 5.6, 5.75, 3.6, 2.4} {
		f.dur[i] = base * 1.2 * rnd(1, 1.35)
		f.phase[i] = rand.Float64()
	}
	f.x1s, f.x1e, f.y1s, f.y1e = rnd(.1, .32), rnd(.68, .9), rnd(.1, .32), rnd(.68, .9)
	f.x2s, f.x2e, f.y2s, f.y2e = rnd(.68, .9), rnd(.1, .32), rnd(.68, .9), rnd(.1, .32)
	f.s1s, f.s1e, f.s2s, f.s2e = rnd(.42, .52), rnd(.62, .75), rnd(.5, .62), rnd(.74, .9)
	return f
}

func w6Clamp01(v float64) float64 { return min(1, max(0, v)) }

func w6Smoothstep(e0, e1, x float64) float64 {
	t := w6Clamp01((x - e0) / (e1 - e0))
	return t * t * (3 - 2*t)
}

func w6Triangle(v float64) float64 {
	t := v - math.Floor(v)
	if t <= .5 {
		return t * 2
	}
	return 2 - t*2
}

func w6Smoother(v float64) float64 { return v * v * (3 - 2*v) }

func w6EaseInOutCubic(v float64) float64 {
	if v < .5 {
		return 4 * v * v * v
	}
	return 1 - math.Pow(-2*v+2, 3)/2
}

func w6Lerp(a, b, t float64) float64 { return a + (b-a)*t }

// w6Mask is the diagonal mask (linear-gradient to top left: transparent
// 0%, opaque 30%–70%, transparent 100%) at a normalized point.
func w6Mask(nx, ny float64) float64 {
	t := ((1 - nx) + (1 - ny)) / 2
	switch {
	case t < .3:
		return t / .3
	case t > .7:
		return (1 - t) / .3
	}
	return 1
}

func (f *w6DotField) draw(pt *ui.Painter, r ui.Rect, tick time.Duration) {
	now := pt.Now()
	if f.start.IsZero() {
		f.start = now
	}
	pt.After(tick)
	el := now.Sub(f.start).Seconds()
	wave := func(i int) float64 { return w6Triangle(el/f.dur[i] + f.phase[i]) }
	cx1 := w6Lerp(f.x1s, f.x1e, w6EaseInOutCubic(wave(0)))
	cy1 := w6Lerp(f.y1s, f.y1e, w6Smoother(wave(1)))
	cx2 := w6Lerp(f.x2s, f.x2e, w6EaseInOutCubic(wave(2)))
	cy2 := w6Lerp(f.y2s, f.y2e, w6Smoother(wave(3)))
	fs1 := .78 * w6Lerp(f.s1s, f.s1e, w6Smoother(wave(4)))
	fs2 := .78 * w6Lerp(f.s2s, f.s2e, w6Smoother(wave(5)))

	// alma-dot-field-opacity: .38 → .56 → .38, ease-in-out.
	ph := math.Mod(now.Sub(f.start).Seconds(), w6DotBreathe.Seconds()) / w6DotBreathe.Seconds()
	half := ph * 2
	if half > 1 {
		half = 2 - half
	}
	layer := (.38 + .18*w6Smoother(half)) * .72

	cols := max(1, int(r.W/w6DotSpacing))
	rows := max(1, int(r.H/w6DotSpacing))
	ox := (r.W - float32(cols-1)*w6DotSpacing) * .5
	oy := (r.H - float32(rows-1)*w6DotSpacing) * .5
	d := float32(w6DotRadius * 2)
	for j := 0; j < rows; j++ {
		ny := .5
		if rows > 1 {
			ny = float64(j) / float64(rows-1)
		}
		ty := r.Y + oy + float32(j)*w6DotSpacing
		for i := 0; i < cols; i++ {
			nx := .5
			if cols > 1 {
				nx = float64(i) / float64(cols-1)
			}
			f1 := 1 - w6Smoothstep(0, fs1, math.Hypot(nx-cx1, ny-cy1))
			f2 := 1 - w6Smoothstep(0, fs2, math.Hypot(nx-cx2, ny-cy2))
			alpha := math.Pow(w6Clamp01(f1*1.2+f2*.82), 1.18)
			if alpha <= .03 {
				continue
			}
			m := w6Mask(nx, ny)
			if m <= 0 {
				continue
			}
			tx := r.X + ox + float32(i)*w6DotSpacing
			pt.Fill(ui.Rect{X: tx - d/2, Y: ty - d/2, W: d, H: d}, f.fg.Alpha(float32(alpha*m*layer)), d/2)
		}
	}
}

// w6ListFooter is the Virtuoso Footer: pending approvals with no tool row
// yet, then the image placeholder or the typing indicator while the turn
// has no reply. It goes under the last row, since a List lays out only
// its rows (what else it holds is built but never placed).
func (a *App) w6ListFooter(c *ui.Context, p *theme.Palette, ts *threadState, msgs []api.Message, generating bool) {
	// Bottom 6.5: the Virtuoso Footer's "pb-2" div, which Chat.tsx
	// always renders (footerContent is a fragment even when empty).
	a.msgPendingFooter(c, p, ts)
	a.browserGuide(c, p, ts, msgs, generating, 0, 39, 13, 19.5+7.75)
	a.y2TypingFooter(c, p, ts, msgs, generating) // y2_origin.go: TypingIndicator (compacting, analysis, orb)
}
