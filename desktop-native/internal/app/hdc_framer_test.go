package app

// framer-motion's curves, written out from motion-dom 12.23 (the version
// origin ships) so the pane's motion can be checked frame by frame against
// what the browser would show: the spring a {duration, bounce} transition
// resolves to (findSpring, then the closed form spring() samples), and the
// cubic-bezier tweens (cubicBezier's binary subdivision).

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// fmSpring is framer's spring {type: "spring", duration, bounce} from 0 to
// 1 at rest, at t: findSpring's ratio and natural frequency, then the
// underdamped or critically damped closed form. It is 1 from duration on,
// as a spring resolved from a duration ends there.
func fmSpring(d time.Duration, bounce float64, t time.Duration) float64 {
	if t <= 0 {
		return 0
	}
	if t >= d {
		return 1
	}
	dur := math.Max(0.01, math.Min(d.Seconds(), 10))
	zeta := math.Max(0.05, math.Min(1, 1-bounce))
	// findSpring, at velocity 0; safeMin is 0.001.
	var envelope, derivative func(w float64) float64
	if zeta < 1 {
		angular := func(w float64) float64 { return w * math.Sqrt(1-zeta*zeta) }
		envelope = func(w float64) float64 {
			return 0.001 - (w*zeta)/angular(w)*math.Exp(-w*zeta*dur)
		}
		derivative = func(w float64) float64 {
			e := zeta * zeta * w * w * dur
			f := math.Exp(-w * zeta * dur)
			factor := 1.0
			if -envelope(w)+0.001 > 0 {
				factor = -1
			}
			return factor * (-e * f) / angular(w*w)
		}
	} else {
		envelope = func(w float64) float64 { return -0.001 + math.Exp(-w*dur)*(w*dur+1) }
		derivative = func(w float64) float64 { return math.Exp(-w*dur) * (-w * dur * dur) }
	}
	w := 5 / dur
	for i := 1; i < 12; i++ { // approximateRoot, rootIterations 12
		w -= envelope(w) / derivative(w)
	}
	k := w * w // mass 1
	damping := zeta * 2 * math.Sqrt(k)
	w0 := math.Sqrt(k)
	ratio := damping / (2 * math.Sqrt(k))
	x := t.Seconds()
	if ratio < 1 {
		wd := w0 * math.Sqrt(1-ratio*ratio)
		env := math.Exp(-ratio * w0 * x)
		return 1 - env*((ratio*w0*1)/wd*math.Sin(wd*x)+math.Cos(wd*x))
	}
	return 1 - math.Exp(-w0*x)*(1+w0*x)
}

// fmBezier is framer's cubicBezier(x1, y1, x2, y2).
func fmBezier(x1, y1, x2, y2 float64) func(float64) float64 {
	calc := func(t, a1, a2 float64) float64 {
		return (((1-3*a2+3*a1)*t+(3*a2-6*a1))*t + 3*a1) * t
	}
	return func(x float64) float64 {
		if x == 0 || x == 1 {
			return x
		}
		lo, hi, t := 0.0, 1.0, 0.0
		for i := 0; i < 12; i++ {
			t = lo + (hi-lo)/2
			cx := calc(t, x1, x2) - x
			if cx > 0 {
				hi = t
			} else {
				lo = t
			}
			if math.Abs(cx) <= 1e-7 {
				break
			}
		}
		return calc(t, y1, y2)
	}
}

var (
	fmEaseOutQuint = fmBezier(.23, 1, .32, 1) // EASE_OUT
	fmEaseOut      = fmBezier(0, 0, .58, 1)   // "easeOut"
)

// fmTween is a tween over d along ease, at t.
func fmTween(d time.Duration, ease func(float64) float64, t time.Duration) float64 {
	if t <= 0 {
		return 0
	}
	if t >= d {
		return 1
	}
	return ease(t.Seconds() / d.Seconds())
}

// Sampled from motion-dom 12.23.23's spring() in node, every 16ms.
func TestHdcFramerReference(t *testing.T) {
	cases := []struct {
		d      time.Duration
		bounce float64
		at     []float64
	}{
		{350 * time.Millisecond, 0, []float64{0, .067574, .207176, .361191, .503142, .623076, .719326, .793982, .850502, .892526, .923334,
			.945669, .961712, .973149, .981249, .986954, .990954, .993746, .995688, .997034, .997964, .998605, 1, 1}},
		{460 * time.Millisecond, .16, []float64{0, .038992, .131453, .249347, .374025, .493813, .602057, .695597, .773592, .836656, .886229,
			.924147, .952346, .972689, .986856, .996300, 1.002231, 1.005630, 1.007264, 1.007722, 1.007442, 1.006739, 1.005833, 1.004870,
			1.003943, 1.003103, 1.002376, 1.001769, 1.001278, 1, 1}},
	}
	for _, cs := range cases {
		for i, want := range cs.at {
			at := time.Duration(i) * 16 * time.Millisecond
			if got := fmSpring(cs.d, cs.bounce, at); math.Abs(got-want) > 2e-6 {
				t.Errorf("spring %v/%v at %v: %.6f, framer %.6f", cs.d, cs.bounce, at, got, want)
			}
		}
	}
}

// TestHdcSpringsAreFramers checks the pane's springs, as mygo runs them,
// against framer's at each 16ms frame: SPRING (the lists closing ranks,
// the segmented thumb, Reveal's height) and MORPH (the subagent glass).
func TestHdcSpringsAreFramers(t *testing.T) {
	cases := []struct {
		name   string
		spring ui.SpringOptions
		d      time.Duration
		bounce float64
	}{
		{"SPRING", hdcSpring, 350 * time.Millisecond, 0},
		{"SPRING (layout)", hdcFlipSpring, 350 * time.Millisecond, 0},
		{"SPRING (sidebar)", hdsSpring.Spring, 350 * time.Millisecond, 0},
		{"MORPH", hdcMorph, 460 * time.Millisecond, .16},
	}
	for _, cs := range cases {
		target := float32(0)
		var v float32
		view := func(c *ui.Context) {
			e := ui.Box(c.Key("b")).Size(10, 10)
			v = e.Spring(hdcMoInK{}, target, cs.spring)
		}
		tt := ui.NewTester(view, 40, 40)
		tt.SetRefreshRate(62.5) // a frame each 16ms
		tt.Frame()
		target = 100
		tt.Frame()
		for i := 1; i <= 40; i++ {
			tt.Advance(16 * time.Millisecond)
			at := time.Duration(i) * 16 * time.Millisecond
			want := 100 * fmSpring(cs.d, cs.bounce, at)
			// framer snaps to the target at its duration, mygo once within
			// its precision: the tail differs by less than that.
			if math.Abs(float64(v)-want) > .25 {
				t.Errorf("%s at %v: %.3f, framer %.3f", cs.name, at, v, want)
			}
		}
	}
}

// TestHdcMoCurves checks the presence variants frame by frame: ITEM and the
// attachment tile on ENTER/LEAVE, a subagent row's MORPH after its delay,
// RISE. Scale and y are read off the element's transformed box, opacity
// off its pixels.
func TestHdcMoCurves(t *testing.T) {
	type want struct{ o, s, y float64 }
	cases := []struct {
		name  string
		mo    hdcMo
		enter func(time.Duration) want
		exit  func(time.Duration) want
	}{
		{"ITEM", hdcMoItem,
			func(t time.Duration) want {
				p := fmTween(220*time.Millisecond, fmEaseOutQuint, t)
				return want{p, .97 + .03*p, 0}
			},
			func(t time.Duration) want {
				p := fmTween(140*time.Millisecond, fmEaseOutQuint, t)
				return want{1 - p, 1 - .03*p, 0}
			}},
		{"tile", hdcMoTile,
			func(t time.Duration) want {
				p := fmTween(220*time.Millisecond, fmEaseOutQuint, t)
				return want{p, .9 + .1*p, 0}
			},
			func(t time.Duration) want {
				p := fmTween(140*time.Millisecond, fmEaseOutQuint, t)
				return want{1 - p, 1 - .1*p, 0}
			}},
		{"RISE", hdcMoRise,
			func(t time.Duration) want {
				p := fmTween(220*time.Millisecond, fmEaseOutQuint, t)
				return want{p, 1, 8 * (1 - p)}
			},
			func(t time.Duration) want {
				p := fmTween(140*time.Millisecond, fmEaseOutQuint, t)
				return want{1 - p, 1, 4 * p}
			}},
		{"row 2", hdcMoRow(2),
			func(t time.Duration) want {
				p := fmSpring(460*time.Millisecond, .16, t-120*time.Millisecond)
				return want{math.Min(p, 1), .97 + .03*p, 8 * (1 - p)}
			},
			func(t time.Duration) want {
				p := fmTween(180*time.Millisecond, fmEaseOut, t)
				return want{1 - p, 1 - .03*p, 0}
			}},
		{"card", hdcMoCard,
			func(t time.Duration) want {
				p := fmSpring(460*time.Millisecond, .16, t)
				return want{math.Min(p, 1), .2 + .8*p, 0}
			},
			func(t time.Duration) want {
				p := fmTween(200*time.Millisecond, fmEaseOutQuint, t)
				return want{1 - p, 1 - .8*p, 0}
			}},
	}
	for _, cs := range cases {
		show, leaving := false, false
		view := func(c *ui.Context) {
			ui.Column(c).Width(200).Height(200).Background(ui.RGB(255, 255, 255)).Padding(50).Children(func() {
				if show {
					e := ui.Box(c.Key("it")).Size(100, 100).Background(ui.RGB(0, 0, 0)).Label("it").TransformOrigin(.5, .5)
					hdcMoPlay(e, cs.mo, leaving, false, true)
				}
			})
		}
		tt := ui.NewTester(view, 200, 200)
		tt.SetRefreshRate(62.5)
		tt.Frame()
		check := func(phase string, at time.Duration, w want) {
			t.Helper()
			r, ok := tt.Find("it")
			if w.o < .02 && !ok {
				return
			}
			if !ok {
				t.Fatalf("%s %s at %v: not shown", cs.name, phase, at)
			}
			s := float64(r.W) / 100
			y := float64(r.Y+r.H/2) - 100
			if math.Abs(s-w.s) > .004 || math.Abs(y-w.y) > .1 {
				t.Errorf("%s %s at %v: scale %.4f y %.2f, framer %.4f %.2f", cs.name, phase, at, s, y, w.s, w.y)
			}
			// The middle pixel, black over white as opaque as the item.
			px := tt.Image().RGBAAt(100, 100)
			if o := 1 - float64(px.R)/255; math.Abs(o-w.o) > .015 {
				t.Errorf("%s %s at %v: opacity %.3f, framer %.3f", cs.name, phase, at, o, w.o)
			}
		}
		show = true
		tt.Frame()
		check("enter", 0, cs.enter(0))
		for i := 1; i <= 40; i++ {
			tt.Advance(16 * time.Millisecond)
			at := time.Duration(i) * 16 * time.Millisecond
			check("enter", at, cs.enter(at))
		}
		tt.Advance(time.Second)
		leaving = true
		tt.Frame()
		for i := 1; i <= 14; i++ {
			tt.Advance(16 * time.Millisecond)
			at := time.Duration(i) * 16 * time.Millisecond
			check("exit", at, cs.exit(at))
		}
	}
}
