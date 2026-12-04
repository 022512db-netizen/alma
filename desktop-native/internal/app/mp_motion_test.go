package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/ledger"
)

func mpNear(a, b, tol float32) bool { return float32(math.Abs(float64(a-b))) <= tol }

// mpInvert finds x in [0,1] with f(x) = y for a rising f.
func mpInvert(f func(float32) float32, y float32) float32 {
	lo, hi := float32(0), float32(1)
	for range 40 {
		m := (lo + hi) / 2
		if f(m) < y {
			lo = m
		} else {
			hi = m
		}
	}
	return (lo + hi) / 2
}

// TestMpFloatInMatchesElectron replays Electron's measured
// userMessageFloatIn frames (d4-out/ref/motion.json, send-message): each
// frame's opacity pins the curve position, and the transform there must
// match; the gap between two frames pins the timing.
func TestMpFloatInMatchesElectron(t *testing.T) {
	// [ms, opacity, scale, translateY] from Chromium's computed style.
	first := [][4]float32{
		{709, .227138, .9659, 13.003},
		{725, .420287, .97942, 8.75369},
		{741, .57726, .990408, 5.30028},
		{794, .851184, 1.00958, -.726041},
		{892, .988332, 1.01918, -3.74331},
	}
	for _, f := range first {
		u := .7 * mpInvert(mpFloatCurve, f[1])
		op, y, sc, _, _, _ := mpFloatIn(u)
		if !mpNear(op, f[1], .002) || !mpNear(sc, f[2], .0005) || !mpNear(y, f[3], .02) {
			t.Errorf("t=%v: native (op %.4f sc %.4f y %.3f), Electron (%.4f %.4f %.3f)", f[0], op, sc, y, f[1], f[2], f[3])
		}
	}
	// Past 70%: opaque, settling from (y -4, 1.02) to rest.
	second := [][3]float32{{1008, 1.01887, -3.77391}, {1042, 1.00442, -.884243}, {1091, 1.00025, -.0491808}}
	for _, f := range second {
		e := 1 + f[2]/4 // y = -4(1-e)
		u := .7 + .3*mpInvert(mpFloatCurve, e)
		op, y, sc, _, _, _ := mpFloatIn(u)
		if op != 1 || !mpNear(sc, f[1], .0005) || !mpNear(y, f[2], .02) {
			t.Errorf("t=%v: native (op %.4f sc %.4f y %.3f), Electron (1 %.4f %.3f)", f[0], op, sc, y, f[1], f[2])
		}
	}
	// Timing: Electron's frames at 709ms and 1042ms are 333ms apart.
	u1 := .7 * mpInvert(mpFloatCurve, .227138)
	u2 := .7 + .3*mpInvert(mpFloatCurve, 1-.884243/4)
	if gap := (u2 - u1) * float32(mpFloatDur/time.Millisecond); !mpNear(gap, 333, 17) {
		t.Errorf("709ms→1042ms spans %.0fms of the native curve, want 333±17 (one frame)", gap)
	}
	if op, y, sc, _, _, shA := mpFloatIn(1); op != 1 || y != 0 || sc != 1 || shA != 0 {
		t.Errorf("rest: op %v y %v sc %v shadow %v, want 1 0 1 0", op, y, sc, shA)
	}
	if op, y, sc, shY, shBlur, shA := mpFloatIn(0); op != 0 || y != 18 || !mpNear(sc, .95, 1e-6) || shY != 24 || shBlur != 36 || !mpNear(shA, .15, 1e-6) {
		t.Errorf("start: %v %v %v %v %v %v, want 0 18 .95 0/24/36/.15", op, y, sc, shY, shBlur, shA)
	}
}

// TestMpSheenAndSmokeKeyframes checks the keyframes index.css gives
// userMessageSheen and messageSmokeLift.
func TestMpSheenAndSmokeKeyframes(t *testing.T) {
	if x, op := mpSheen(0); x != -1.2 || op != 0 {
		t.Errorf("sheen 0%%: x %v op %v, want -1.2 0", x, op)
	}
	if _, op := mpSheen(.3); !mpNear(op, .55, 1e-4) {
		t.Errorf("sheen 30%%: op %v, want .55", op)
	}
	if x, op := mpSheen(1); !mpNear(x, 1.4, 1e-4) || !mpNear(op, 0, 1e-4) {
		t.Errorf("sheen 100%%: x %v op %v, want 1.4 0", x, op)
	}
	// translate runs 0%→100% on one ease-out interval (opacity alone has 30%).
	if x, _ := mpSheen(.5); !mpNear(x, -1.2+2.6*mpCSSEaseOut(.5), 1e-5) {
		t.Errorf("sheen 50%%: x %v", x)
	}
	if op, y, sc, b := mpSmoke(0); op != 1 || y != 0 || sc != 1 || b != 0 {
		t.Errorf("smoke 0%%: %v %v %v %v", op, y, sc, b)
	}
	if op, y, sc, b := mpSmoke(1); !mpNear(op, 0, 1e-5) || !mpNear(y, -20, 1e-4) || !mpNear(sc, 1.1, 1e-5) || !mpNear(b, 8, 1e-4) {
		t.Errorf("smoke 100%%: %v %v %v %v, want 0 -20 1.1 8", op, y, sc, b)
	}
	if op, _, _, _ := mpSmoke(.5); !mpNear(op, 1-cssEase(.5), 1e-5) {
		t.Errorf("smoke 50%%: op %v, want 1-ease(.5)", op)
	}
}

// TestMpShimmerBand checks the shimmer gradient (transparent 0%, color 40%
// to 60%, transparent 100% over a band half the text wide) sweeping from
// -50% to 125% of the text in one 2s period.
func TestMpShimmerBand(t *testing.T) {
	for _, c := range []struct{ x, t, want float32 }{
		{0, 0, 0},    // band covers [-.5, 0]: the text starts dark
		{.2, .4, 0},  // left = .2: the band covers [.2, .7]
		{.45, .4, 1}, // its middle 40%-60%
		{.7, .4, 0},
		{.3, .4, .5},
		{1, 1, 0}, // band past the text at the period's end
	} {
		if got := mpShimmerBand(c.x, c.t); !mpNear(got, c.want, 1e-4) {
			t.Errorf("band(x=%v, t=%v) = %v, want %v", c.x, c.t, got, c.want)
		}
	}
	if mpShimmerPeriod != 2*time.Second {
		t.Errorf("period %v, want 2s", mpShimmerPeriod)
	}
}

// TestMpSelectSnapsShut: a closed Select has no exit (Radix Select unmounts
// at once); reopening starts the enter from scratch.
func TestMpSelectSnapsShut(t *testing.T) {
	var p presence
	if !mpSelectShown(&p, true) {
		t.Fatal("open: not shown")
	}
	if mpSelectShown(&p, false) {
		t.Error("closed: still shown, want snap shut")
	}
	if !mpSelectShown(&p, true) {
		t.Error("reopened: not shown")
	}
}

// TestMpUserBubbleFloat renders a just-sent bubble and samples it on the
// tester clock: transparent and 18px low at first, opaque and 4px high at
// 70%, at rest after 450ms with no frame requested.
func TestMpUserBubbleFloat(t *testing.T) {
	a := &App{}
	m := &api.Message{ID: "u1", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	view := func(c *ui.Context) {
		ui.Column(c).Width(300).Height(200).Background(ui.RGB(255, 255, 255)).Children(func() {
			ui.Box(c).Height(60)
			ui.Row(c).Children(func() {
				a.mpUserBubble(c, m, ui.Box(c.Key("bubble")).Width(200).Height(40).Background(ui.RGB(255, 0, 0)))
			})
		})
	}
	tt := ui.NewTester(view, 300, 200)
	tt.Frame()
	top := func() int { // first row (x=100) that is mostly red
		img := tt.Image()
		for y := 0; y < 200; y++ {
			if px := img.RGBAAt(100, y); px.R > 200 && px.G < 128 {
				return y
			}
		}
		return -1
	}
	if y := top(); y != -1 {
		t.Errorf("first frame: red at %d, want transparent", y)
	}
	tt.Advance(315 * time.Millisecond) // 70%: y -4, scale 1.02 around the middle
	if y := top(); y < 54 || y > 57 {
		t.Errorf("at 70%%: top %d, want ≈55.6 (60 - 4 - 0.4)", y)
	}
	tt.Advance(400 * time.Millisecond)
	if y := top(); y != 60 {
		t.Errorf("settled: top %d, want 60", y)
	}
	if tt.FramePending() {
		t.Error("settled bubble still asks for frames")
	}
}

// TestMpSmokeAndFinish: a deleted message is tombstoned at once, lifts and
// fades on the row, and leaves the list when the smoke finishes.
func TestMpSmokeAndFinish(t *testing.T) {
	a := &App{states: map[string]*threadState{}}
	ts := &threadState{id: "t1", ledger: ledger.New(), accs: map[string]*api.Accumulator{},
		data: &api.ThreadWithMessages{Messages: []api.Message{{ID: "m1"}, {ID: "m2"}}}}
	a.states["t1"] = ts
	a.mpDeleteMessage(ts, "m1")
	if !ts.ledger.IsTombstoned("m1") || !a.mpSmoking("m1") {
		t.Fatal("delete: want tombstone and smoke at once")
	}
	view := func(c *ui.Context) {
		ui.Column(c).Width(200).Height(200).Background(ui.RGB(255, 255, 255)).Children(func() {
			ui.Box(c).Height(80)
			row := ui.Box(c.Key("row")).Width(200).Height(40).Background(ui.RGB(0, 0, 255))
			a.mpRowSmoke(c, row, "m1")
		})
	}
	tt := ui.NewTester(view, 200, 200)
	tt.Frame()
	blue := func() float32 { return 1 - float32(tt.Image().RGBAAt(100, 90).R)/255 }
	if v := blue(); v < .95 {
		t.Errorf("smoke start: alpha %.2f, want ≈1", v)
	}
	tt.Advance(300 * time.Millisecond) // ease(.5) ≈ .80: opacity ≈ .2, blurred
	if v := blue(); v > .35 || v < .05 {
		t.Errorf("smoke at 300ms: alpha %.2f, want ≈.2", v)
	}
	tt.Advance(400 * time.Millisecond)
	if v := blue(); v > .02 {
		t.Errorf("smoke done: alpha %.2f, want gone", v)
	}
	if tt.FramePending() {
		t.Error("finished smoke still asks for frames")
	}
	a.mpFinishSmoke("m1")
	if a.mpSmoking("m1") || len(ts.data.Messages) != 1 || ts.data.Messages[0].ID != "m2" {
		t.Errorf("finish: smoking %v, messages %v", a.mpSmoking("m1"), ts.data.Messages)
	}
}

// TestMpHeroFade: the hero fades in over 250ms on CSS ease-out.
func TestMpHeroFade(t *testing.T) {
	a := &App{}
	view := func(c *ui.Context) {
		ui.Column(c).Width(100).Height(100).Background(ui.RGB(255, 255, 255)).Children(func() {
			a.mpHeroFade(c, ui.Box(c.Key("h")).Width(100).Height(100).Background(ui.RGB(0, 0, 0)))
		})
	}
	tt := ui.NewTester(view, 100, 100)
	tt.Frame()
	dark := func() float32 { return 1 - float32(tt.Image().RGBAAt(50, 50).R)/255 }
	if v := dark(); v > .05 {
		t.Errorf("first frame: %.2f, want 0", v)
	}
	tt.Advance(125 * time.Millisecond)
	if v, want := dark(), mpCSSEaseOut(.5); !mpNear(v, want, .06) {
		t.Errorf("at 125ms: %.2f, want %.2f", v, want)
	}
	tt.Advance(200 * time.Millisecond)
	if v := dark(); v < .99 {
		t.Errorf("settled: %.2f, want 1", v)
	}
}

// TestMpPulseCurve: animate-pulse is 2s, 1 → .5 → 1 on cubic-bezier(.4,0,.6,1).
func TestMpPulseCurve(t *testing.T) {
	var got []float32
	view := func(c *ui.Context) {
		e := ui.Box(c.Key("p")).Width(10).Height(10)
		got = append(got, g5Pulse(e))
	}
	tt := ui.NewTester(view, 20, 20)
	tt.Frame()
	start := got[len(got)-1]
	tt.Advance(time.Second)
	mid := got[len(got)-1]
	tt.Advance(500 * time.Millisecond)
	q := got[len(got)-1]
	if !mpNear(start, 1, .02) || !mpNear(mid, .5, .02) {
		t.Errorf("pulse: start %.3f mid %.3f, want 1 and .5", start, mid)
	}
	// 1.5s: k = bezier(.4,0,.6,1)(.5) = .5 → .75
	if !mpNear(q, .75, .03) {
		t.Errorf("pulse at 1.5s: %.3f, want .75", q)
	}
}

// TestMpSentBubbleFloatsOnce: the server's row taking the optimistic
// bubble's place (a new id) keeps the bubble's entry, so the float-in is
// not played a second time once the first has settled — by the echoed
// optimisticId, and by position (same thread and depth) when none is
// echoed. A message of its own still floats in.
func TestMpSentBubbleFloatsOnce(t *testing.T) {
	for _, echo := range []bool{true, false} {
		a := &App{}
		depth := 4
		now := time.Now().UTC().Format(time.RFC3339Nano)
		oid := ledger.OptimisticID("1")
		opt := &api.Message{ID: oid, ThreadID: "t", CreatedAt: now, Message: api.UIMessage{ID: oid, Role: "user"},
			Metadata: api.Meta{Depth: &depth, OptimisticID: oid}}
		real := &api.Message{ID: "m-real", ThreadID: "t", CreatedAt: now, Message: api.UIMessage{ID: "m-real", Role: "user"},
			Metadata: api.Meta{Depth: &depth}}
		if echo {
			real.Metadata.OptimisticID = oid
		}
		cur := opt
		view := func(c *ui.Context) {
			ui.Column(c).Width(300).Height(200).Background(ui.RGB(255, 255, 255)).Children(func() {
				ui.Box(c).Height(60)
				ui.Row(c).Children(func() {
					a.mpUserBubble(c, cur, ui.Box(c.Key("bubble")).Width(200).Height(40).Background(ui.RGB(255, 0, 0)))
				})
			})
		}
		tt := ui.NewTester(view, 300, 200)
		tt.Frame()
		tt.Advance(600 * time.Millisecond) // the float-in has settled
		cur = real                         // the server's row lands
		tt.Frame()
		if px := tt.Image().RGBAAt(100, 70); px.R < 200 || px.G > 128 {
			t.Errorf("echo=%v: the server's row floats in again (pixel %v at rest)", echo, px)
		}
		if tt.FramePending() {
			t.Errorf("echo=%v: the server's row restarts the entry motion", echo)
		}
		if a.mp.entry[real.ID] != a.mp.entry[oid] {
			t.Errorf("echo=%v: the server's row has an entry of its own", echo)
		}
		// Another message sent after it is its own send and floats in.
		d2 := depth + 2
		next := &api.Message{ID: "m-next", ThreadID: "t", CreatedAt: now, Message: api.UIMessage{ID: "m-next", Role: "user"},
			Metadata: api.Meta{Depth: &d2}}
		cur = next
		tt.Frame()
		if !tt.FramePending() {
			t.Errorf("echo=%v: a new message no longer floats in", echo)
		}
	}
}
