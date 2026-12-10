package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mrRedAt reports how red the pixel at (x, y) is over white: 0 white,
// 1 pure red (the green channel falls as red covers it).
func mrRedAt(tt *ui.Tester, x, y int) float32 {
	px := tt.Image().RGBAAt(x, y)
	return 1 - float32(px.G)/255
}

// TestMrTipBaseExit: a TooltipBase tip enters, and once the pointer
// leaves its ghost fades out over 150ms ease, then asks for no frames.
func TestMrTipBaseExit(t *testing.T) {
	var st *mrTipState
	view := func(c *ui.Context) {
		ui.Column(c).Width(300).Height(200).Background(ui.RGB(255, 255, 255)).Children(func() {
			ui.Box(c).Height(150)
			ui.Row(c).Children(func() {
				ui.Box(c).Width(100)
				b := ui.Box(c.Key("anc")).Size(40, 20).Label("anchor")
				st = ui.Local(b, mrTipStateKey{}, func() mrTipState { return mrTipState{} })
				mrTipBase(c, b, "t", .5, 1, 0, slide, func(tip ui.Element) {
					tip.AttachTo(b, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0).Size(60, 30).Background(ui.RGB(255, 0, 0))
				})
			})
		})
	}
	tt := ui.NewTester(view, 300, 200)
	tt.Frame()
	tt.Move(120, 160)
	tt.Advance(time.Second)
	// The tip sits 6 over the anchor: y 114..144, x 90..150.
	if r := mrRedAt(tt, 120, 129); r < .95 {
		t.Fatalf("hovered: tip red %.2f, want shown", r)
	}
	tt.Move(10, 10)
	tt.Advance(75 * time.Millisecond) // half way: ease(.5) ≈ .8 gone
	r := mrRedAt(tt, 120, 129)
	if r < .05 || r > .6 {
		t.Errorf("75ms into the exit: red %.2f, want fading (≈.2)", r)
	}
	tt.Advance(200 * time.Millisecond)
	if r := mrRedAt(tt, 120, 129); r > .01 {
		t.Errorf("exit done: red %.2f, want gone", r)
	}
	if st.leaving {
		t.Error("exit done: still leaving")
	}
	if tt.FramePending() {
		t.Error("exit done: still asks for frames")
	}
}

// TestMrComposerTip: the composer's app tooltip opens the frame the
// pointer lands (delay 0), shuts on a press, and fades out.
func TestMrComposerTip(t *testing.T) {
	theme.RegisterFonts()
	a := &App{}
	p := theme.Light()
	delete(mrCmpTips, "k")
	view := func(c *ui.Context) {
		ui.Column(c).Width(300).Height(200).Padding(100).Children(func() {
			b := ui.ButtonBase(c.Key("btn")).Size(26, 26).Label("Stop")
			a.mrTooltip(c, p, b, "k", mrTop, 0, true, func() { mrTipText(c, p, "Stop generation") })
		})
	}
	tt := ui.NewTester(view, 300, 200)
	tt.Frame()
	if tt.HasText("Stop generation") {
		t.Fatal("tip shown before hover")
	}
	tt.Move(113, 113)
	tt.Frame()
	if !tt.HasText("Stop generation") {
		t.Fatal("hovered: no tip on the first frame (delay 0)")
	}
	tt.Advance(200 * time.Millisecond)
	if r, ok := tt.Find("Stop generation"); !ok || r.Y+r.H > 100 {
		t.Errorf("tip at %v, want above the button (side top)", r)
	}
	tt.Press(113, 113)
	tt.Release(113, 113)
	tt.Advance(300 * time.Millisecond)
	tt.Frame() // presence drops the faded panel on the frame after its exit
	if tt.HasText("Stop generation") {
		t.Error("pressed: tip still shown")
	}
	if tt.FramePending() {
		t.Error("closed tip still asks for frames")
	}
}

// TestMrCtxPos: Radix's context-menu placement, flipping left near the
// right edge and shifting up near the bottom.
func TestMrCtxPos(t *testing.T) {
	cases := []struct {
		px, py, w, h float32
		x, y, dx     float32
	}{
		{100.7, 50.2, 156, 200, 102, 50, -slide}, // room: right of the pointer, from the left
		{1200, 50, 156, 200, 1042, 50, slide},    // right edge: flipped, from the right
		{100, 700, 156, 200, 102, 600, -slide},   // bottom: shifted up
		{1279, 799, 156, 200, 1121, 600, slide},  // the corner: both
		{80, 10, 156, 0, 82, 10, -slide},         // not yet measured: no shift
		{1200, 10, 1270, 0, 0, 10, slide},        // fits neither: the side that overflows less, kept in
	}
	for _, k := range cases {
		x, y, dx := mrCtxPos(1280, 800, k.px, k.py, k.w, k.h)
		if x != k.x || y != k.y || dx != k.dx {
			t.Errorf("at (%v,%v) %vx%v: (%v,%v,%v), want (%v,%v,%v)", k.px, k.py, k.w, k.h, x, y, dx, k.x, k.y, k.dx)
		}
	}
}

// TestMrMetaDip: the title metadata keeps the old summary 70ms while it
// dips toward .68, then shows the new one and rises back over 160ms.
func TestMrMetaDip(t *testing.T) {
	var s mrMetaState
	t0 := time.Unix(1000, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	old, nu := mrMetaHeld{n: 3}, mrMetaHeld{n: 9}
	if h, v := s.step(at(0), "a", old); h.n != 3 || v != 1 {
		t.Fatalf("first: %v %v, want 3 1 (no dip on mount)", h.n, v)
	}
	if h, v := s.step(at(10), "a", mrMetaHeld{n: 4}); h.n != 4 || v != 1 {
		t.Errorf("same thread: %v %v, want the live info at once", h.n, v)
	}
	if h, v := s.step(at(20), "b", nu); h.n != 4 || v != 1 {
		t.Errorf("switch: %v %v, want old info at 1", h.n, v)
	}
	v40 := float32(1 - .32*cvSettleEase(40.0/160))
	if h, v := s.step(at(60), "b", nu); h.n != 4 || !mpNear(v, v40, 1e-4) {
		t.Errorf("40ms in: %v %.4f, want old info, %.4f", h.n, v, v40)
	}
	if b := mrMetaBlur(.68); !mpNear(b, .8, 1e-4) {
		t.Errorf("blur at .68: %v, want .8", b)
	}
	v70 := float32(1 - .32*cvSettleEase(70.0/160))
	want := v70 + (1-v70)*cvSettleEase(10.0/160)
	if h, v := s.step(at(100), "b", nu); h.n != 9 || !mpNear(v, want, 1e-4) {
		t.Errorf("80ms in: %v %.4f, want the new info rising, %.4f", h.n, v, want)
	}
	if h, v := s.step(at(260), "b", nu); h.n != 9 || v != 1 || s.phase != mrMetaIdle {
		t.Errorf("done: %v %v phase %v, want 9 1 idle", h.n, v, s.phase)
	}
}

// TestMrBrailleSpinner: WorkingIndicator's frames advance every other
// tick, and the glyph inks the h-3 w-3 box.
func TestMrBrailleSpinner(t *testing.T) {
	tick := 40 * time.Millisecond
	for _, k := range []struct {
		ms   int64
		want int
	}{{0, 0}, {79, 0}, {80, 1}, {559, 6}, {640, 8}, {800, 0}} {
		if f := mrBrailleFrame(k.ms*int64(time.Millisecond), tick); f != k.want {
			t.Errorf("%dms: frame %d, want %d", k.ms, f, k.want)
		}
	}
	theme.RegisterFonts()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(40).Height(40).Padding(15).Background(ui.RGB(255, 255, 255)).Children(func() {
			mrBrailleSpinner(c)
		})
	}, 40, 40)
	tt.Frame()
	img, ink := tt.Image(), 0
	for y := 10; y < 30; y++ {
		for x := 10; x < 30; x++ {
			if px := img.RGBAAt(x, y); px.R < 230 {
				ink++
			}
		}
	}
	if ink < 4 {
		t.Errorf("spinner inked %d pixels, want a glyph", ink)
	}
}

// TestMrTipBaseSharedLabel: two anchors with one label (every file link is
// "Preview in sidebar") keep their own tips: hovering the second shows its
// tip whole, and the first anchor, at rest, does not turn it into a ghost.
func TestMrTipBaseSharedLabel(t *testing.T) {
	view := func(c *ui.Context) {
		ui.Column(c).Width(300).Height(200).Background(ui.RGB(255, 255, 255)).Children(func() {
			ui.Box(c).Height(150)
			ui.Row(c).Children(func() {
				for i, x := range []float32{20, 100} {
					ui.Box(c).Width(x - float32(i)*60)
					b := ui.Box(c.Key(i)).Size(40, 20).Label("anchor")
					mrTipBase(c, b, "same", .5, 1, 0, slide, func(tip ui.Element) {
						tip.AttachTo(b, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0).Size(30, 30).Background(ui.RGB(255, 0, 0))
					})
				}
			})
		})
	}
	tt := ui.NewTester(view, 300, 200)
	tt.Frame()
	tt.Move(120, 160)
	tt.Advance(time.Second)
	if r := mrRedAt(tt, 120, 129); r < .95 {
		t.Fatalf("second anchor hovered: tip red %.2f, want shown", r)
	}
	tt.Advance(100 * time.Millisecond)
	if r := mrRedAt(tt, 120, 129); r < .95 {
		t.Errorf("still hovered: tip red %.2f, want shown", r)
	}
}
