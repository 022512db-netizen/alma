package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The appshot "fly to composer" overlay: electron/services/appshotOverlay.ts.
// One persistent, click-through, always-on-top window over the union of
// the displays plays the shot from the captured window's frame into the
// composer's drop target: materialise, shrink and float up, hover, fly,
// snap, bloom, settle, fade.

const gwmFlyDuration = 1100 * time.Millisecond

// gwmFlyKey is one keyframe of the WAAPI timeline: translate is in units
// of the full centre-to-centre delta (0 or 1) plus liftY, scale is in
// units of the lift scale (lift) or the dest scale (dst).
type gwmFlyKey struct {
	offset  float64
	toDst   float64 // 0 = at the source, 1 = at the dest centre
	lift    float64 // 0 or 1: the −80px lift
	scale   float64 // multiplier on the scale of the stage
	stage   int     // 0 source scale, 1 lift scale, 2 dest scale
	radius  float64 // multiplier on radius (with its floor)
	floor   float64
	opacity float64
	ease    [4]float64 // the easing into the next key
}

var gwmFlyKeys = []gwmFlyKey{
	{0, 0, 0, 1, 0, 1, 0, 0, [4]float64{0.22, 0.8, 0.36, 1}},
	{0.06, 0, 0, 1, 0, 1, 0, 1, [4]float64{0.32, 0.72, 0, 1}},
	{0.32, 0, 1, 1, 1, 0.9, 10, 1, [4]float64{0, 0, 1, 1}},
	{0.40, 0, 1, 1, 1, 0.9, 10, 1, [4]float64{0.4, 0, 0.2, 1}},
	{0.85, 1, 0, 1, 2, 0.6, 6, 1, [4]float64{0.34, 1.10, 0.40, 1}},
	{0.91, 1, 0, 0.92, 2, 0.6, 6, 1, [4]float64{0.22, 1, 0.36, 1}},
	{0.95, 1, 0, 1.06, 2, 0.6, 6, 1, [4]float64{0.4, 0, 0.2, 1}},
	{0.98, 1, 0, 1, 2, 0.6, 6, 1, [4]float64{0, 0, 0.58, 1}}, // ease-out
	{1, 1, 0, 1, 2, 0.6, 6, 0, [4]float64{0, 0, 1, 1}},
}

// gwmBezier is CSS cubic-bezier(x1,y1,x2,y2) at progress x.
func gwmBezier(e [4]float64, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	bx := func(t float64) float64 { return 3*e[0]*t*(1-t)*(1-t) + 3*e[2]*t*t*(1-t) + t*t*t }
	by := func(t float64) float64 { return 3*e[1]*t*(1-t)*(1-t) + 3*e[3]*t*t*(1-t) + t*t*t }
	lo, hi := 0.0, 1.0
	t := x
	for range 40 {
		v := bx(t)
		if math.Abs(v-x) < 1e-6 {
			break
		}
		if v < x {
			lo = t
		} else {
			hi = t
		}
		t = (lo + hi) / 2
	}
	return by(t)
}

// gwmFlyFrame is the shot at progress p of the timeline.
type gwmFlyFrame struct {
	dx, dy, sx, sy, radius, opacity float64
}

func gwmFlyAt(p float64, src, dst mygo.Rectangle, radius float64) gwmFlyFrame {
	const liftScale, liftY = 0.36, -80.0
	dx := float64(dst.X) + float64(dst.Width)/2 - float64(src.X) - float64(src.Width)/2
	dy := float64(dst.Y) + float64(dst.Height)/2 - float64(src.Y) - float64(src.Height)/2
	dsx := float64(dst.Width) / math.Max(1, float64(src.Width))
	dsy := float64(dst.Height) / math.Max(1, float64(src.Height))
	val := func(k gwmFlyKey) gwmFlyFrame {
		sx, sy := 1.0, 1.0
		switch k.stage {
		case 1:
			sx, sy = liftScale, liftScale
		case 2:
			sx, sy = dsx, dsy
		}
		return gwmFlyFrame{
			dx: k.toDst * dx, dy: k.toDst*dy + k.lift*liftY,
			sx: sx * k.scale, sy: sy * k.scale,
			radius:  math.Max(k.floor, radius*k.radius),
			opacity: k.opacity,
		}
	}
	p = math.Min(1, math.Max(0, p))
	for i := 0; i < len(gwmFlyKeys)-1; i++ {
		a, b := gwmFlyKeys[i], gwmFlyKeys[i+1]
		if p > b.offset && i < len(gwmFlyKeys)-2 {
			continue
		}
		t := 0.0
		if b.offset > a.offset {
			t = gwmBezier(a.ease, (p-a.offset)/(b.offset-a.offset))
		}
		va, vb := val(a), val(b)
		lerp := func(x, y float64) float64 { return x + (y-x)*t }
		return gwmFlyFrame{lerp(va.dx, vb.dx), lerp(va.dy, vb.dy), lerp(va.sx, vb.sx), lerp(va.sy, vb.sy), lerp(va.radius, vb.radius), lerp(va.opacity, vb.opacity)}
	}
	return val(gwmFlyKeys[len(gwmFlyKeys)-1])
}

type gwmFly struct {
	win      *mygo.Window
	img      *ui.Bitmap
	icon     ui.ImageSource
	src, dst mygo.Rectangle // in the overlay's coordinates
	start    time.Time
	radius   float64
	done     chan struct{}
}

var gwmFlyState *gwmFly

func gwmDisplayUnion() (mygo.Rectangle, bool) {
	ds := mygo.Screen.Displays()
	if len(ds) == 0 {
		return mygo.Rectangle{}, false
	}
	x0, y0, x1, y1 := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, d := range ds {
		b := d.Bounds
		x0, y0 = min(x0, b.X), min(y0, b.Y)
		x1, y1 = max(x1, b.X+b.Width), max(y1, b.Y+b.Height)
	}
	return mygo.Rectangle{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}, true
}

// gwmFlyDest is the fallback landing rect: 132² inset 32 from the main
// window's bottom-right (measureComposerDestFrame's fallback).
func gwmFlyDest(win mygo.Rectangle) mygo.Rectangle {
	const side, margin = 132, 32
	return mygo.Rectangle{X: win.X + win.Width - side - margin, Y: win.Y + win.Height - side - margin, Width: side, Height: side}
}

// gwmPlayAppshotFly plays the shot (PNG or JPEG bytes) from src to dst, in
// screen coordinates. A nil dst lands at gwmFlyDest of the main window.
// icon (may be nil) is the captured app's badge. It must run on the main
// thread; the returned channel closes when the animation has ended (or at
// once when there is nothing to play).
func (a *App) gwmPlayAppshotFly(img []byte, src mygo.Rectangle, dst *mygo.Rectangle, icon ui.ImageSource) <-chan struct{} {
	done := make(chan struct{})
	bm, err := ui.DecodeBitmap(img)
	union, ok := gwmDisplayUnion()
	if err != nil || !ok || len(img) == 0 || src.Width <= 0 || src.Height <= 0 {
		close(done)
		return done
	}
	to := mygo.Rectangle{}
	switch {
	case dst != nil:
		to = *dst
	case a.win != nil:
		to = gwmFlyDest(a.win.Bounds())
	default:
		close(done)
		return done
	}
	// The last flight has usually landed already and gwmFlyView closed its
	// done: closing it again panicked and quit the app on every appshot
	// after the first.
	gwmFlyEnd(gwmFlyState)
	var win *mygo.Window
	if gwmFlyState != nil && gwmFlyState.win != nil && !gwmFlyState.win.IsDestroyed() {
		win = gwmFlyState.win
	}
	local := func(r mygo.Rectangle) mygo.Rectangle {
		r.X -= union.X
		r.Y -= union.Y
		return r
	}
	f := &gwmFly{win: win, img: bm, icon: icon, src: local(src), dst: local(to), start: time.Now(), radius: 14, done: done}
	gwmFlyState = f
	if win == nil {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Alma", X: union.X, Y: union.Y, Width: union.Width, Height: union.Height,
			Frameless: true, Transparent: true, DisableShadow: true, DisableResize: true, DisableMove: true,
			DisableMinimize: true, DisableMaximize: true, SkipTaskbar: true, AlwaysOnTop: true, Panel: true,
			Hidden:  true,
			Content: ui.View(func(c *ui.Context) { gwmFlyView(c) }),
		})
		win.SetIgnoreMouseEvents(true)
		c2ScreenSaverLevel(win) // c2_level_darwin.go: 'screen-saver', over the menu bar
		f.win = win
	}
	if b := win.Bounds(); b != union {
		win.SetBounds(union)
	}
	win.ShowInactive()
	win.Invalidate()
	return done
}

// gwmFlyEnd closes f's done once; f may be nil or already ended. Main
// thread.
func gwmFlyEnd(f *gwmFly) {
	if f == nil || f.done == nil {
		return
	}
	close(f.done)
	f.done = nil
}

func gwmFlyView(c *ui.Context) {
	c.Root().Background(ui.Transparent) // the window is see-through, not the theme's
	f := gwmFlyState
	if f == nil || f.img == nil {
		return
	}
	p := float64(c.Now().Sub(f.start)) / float64(gwmFlyDuration)
	if p >= 1 {
		f.img = nil
		gwmFlyEnd(f)
		// Hide after this frame, unless the next shot took the window.
		w := f.win
		go mygo.RunOnMain(func() {
			if gwmFlyState == f && w != nil && !w.IsDestroyed() {
				w.Hide()
			}
		})
		return
	}
	c.After(time.Second / 120)
	gwmFlyShot(c, f, gwmFlyAt(p, f.src, f.dst, f.radius))
}

// gwmFlyShot draws the card for frame fr: .shot and its .badge.
func gwmFlyShot(c *ui.Context, f *gwmFly, fr gwmFlyFrame) {
	sw, sh := float32(f.src.Width), float32(f.src.Height)
	ui.Box(c).Fill().Children(func() {
		shot := ui.Box(c.Key("shot")).Absolute().Left(float32(f.src.X)).Top(float32(f.src.Y)).Size(sw, sh).
			TransformOrigin(0.5, 0.5).Scale(float32(fr.sx), float32(fr.sy)).Translate(float32(fr.dx), float32(fr.dy)).
			Opacity(float32(fr.opacity)).Radius(float32(fr.radius)).
			Shadow(0, 22, 70, 0, ui.RGBA(0, 0, 0, 0.32)).Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.20))
		shot.Children(func() {
			ui.Box(c).Fill().Radius(float32(fr.radius)).Clip().Children(func() {
				ui.Image(c, f.img).Fill().Fit(ui.Cover)
			})
			if f.icon != nil {
				// width 22%, 44..96, centred on the bottom edge.
				bs := min(max(sw*0.22, 44), 96)
				ui.Box(c.Key("badge")).Absolute().Left((sw-bs)/2).Top(sh-bs/2).Size(bs, bs).Radius(bs/2).
					Background(ui.RGBA(20, 20, 20, 0.6)).
					Shadow(0, 0, 0, 4, ui.RGBA(255, 255, 255, 0.95)).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.35)).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.20)).
					Clip().Children(func() { ui.Image(c, f.icon).Fill().Fit(ui.Cover) })
			}
		})
	})
}
