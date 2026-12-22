package app

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestMascotLives: the sidebar's Alma card shows her (Discord: Alex): her
// art loads, she is drawn in her disc, she blinks and glances on her own,
// looks up in thought while her conversation works and smiles when a turn
// ends, and holds still when the system asks for less motion.
func TestMascotLives(t *testing.T) {
	if !mascotLoad() {
		t.Fatal("mascot art did not load")
	}
	var m *mascotState
	working := false
	reduce := false
	view := func(c *ui.Context) {
		now := c.Now()
		if m == nil {
			m = newMascotState(now)
		}
		m.setWorking(working, now)
		still := c.Preferences().ReduceMotion
		ui.Box(c).Size(60, 60).Draw(func(pt *ui.Painter, r ui.Rect) {
			if !still {
				m.advance(pt.Now())
			}
			m.paint(pt, r, ui.Hex("#e9e9ee"))
			if !still {
				pt.AnimationFrameRate(mascotFPS)
			}
		})
	}
	tt := ui.NewTester(view, 60, 60)
	tt.SetScale(2)
	tt.Frame()
	shot := func(name string) *image.RGBA {
		img := tt.Image()
		if dir := os.Getenv("MASCOT_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err == nil {
				_ = png.Encode(f, img)
				_ = f.Close()
			}
		}
		return img
	}
	img := shot("idle")
	dark := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.A > 200 && c.R < 60 && c.G < 60 && c.B < 60 {
				dark++
			}
		}
	}
	if dark < 200 {
		t.Fatalf("only %d ink pixels: her line art is not drawn", dark)
	}
	if !tt.FramePending() {
		t.Fatal("she asks for no frames: frozen")
	}

	// She blinks within a few seconds on her own.
	blinked := false
	for range 400 {
		tt.Advance(20 * time.Millisecond)
		if m.open.v < 0.2 {
			blinked = true
			shot("blink")
			break
		}
	}
	if !blinked {
		t.Error("no blink in 8s")
	}

	// Working: she looks up and away, in thought.
	working = true
	tt.Frame()
	tt.Advance(1500 * time.Millisecond)
	if m.eyeY.v > -0.5 || m.eyeX.v > -0.4 {
		t.Errorf("working: eyes at (%.2f, %.2f), want up and to the side", m.eyeX.v, m.eyeY.v)
	}
	shot("think")

	// The turn ends: a smile, eyes closed in a happy arc, then back.
	working = false
	tt.Frame()
	tt.Advance(800 * time.Millisecond)
	if m.smile.v < 0.8 || m.open.v > 0.2 {
		t.Errorf("turn over: smile %.2f open %.2f, want smiling with eyes shut", m.smile.v, m.open.v)
	}
	shot("happy")
	tt.Advance(3 * time.Second)
	if m.smile.v > 0.2 {
		t.Errorf("still smiling (%.2f) long after the turn", m.smile.v)
	}

	// Less motion: drawn, asking for no frames.
	m = nil
	reduce = true
	tt2 := ui.NewTester(view, 60, 60)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: reduce, TextScale: 1})
	tt2.Frame()
	tt2.Advance(100 * time.Millisecond)
	if tt2.FramePending() {
		t.Error("reduced motion: she still asks for frames")
	}
}

// TestMascotSettlesBehindOtherApps: behind other apps she wakes only for
// what she does on her own; untilNext points at her next blink or glance.
func TestMascotSettlesBehindOtherApps(t *testing.T) {
	now := time.Unix(1000, 0)
	m := newMascotState(now)
	if !m.settled() {
		t.Fatal("a new figure should be at rest")
	}
	if d := m.untilNext(now); d < time.Second || d > 2*time.Second {
		t.Errorf("first event in %v, want the first blink 1.5s in", d)
	}
	m.setWorking(true, now)
	m.advance(now.Add(50 * time.Millisecond))
	if m.settled() {
		t.Error("turning to think: should be moving")
	}
}

// Discord: Shovelry — when idle without sway the mascot stays settled, and
// when dormant (unfocused or idle past mascotIdleSleep) she stops triggering
// spontaneous blinks/glances and returns to neutral rest at 0 FPS.
func TestMascotIdleSettlesWithoutSway(t *testing.T) {
	now := time.Unix(2000, 0)
	m := newMascotState(now)
	m.setSway(false)
	m.advance(now.Add(100 * time.Millisecond))
	if !m.settled() {
		t.Fatalf("idle mascot without sway should stay settled: yaw=%+v pitch=%+v roll=%+v", m.yaw, m.pitch, m.roll)
	}

	// Trigger a glance & blink, then go dormant (e.g. window unfocused).
	m.advance(now.Add(3 * time.Second))
	m.setDormant(true, now.Add(3*time.Second))
	cur := now.Add(3 * time.Second)
	for range 300 {
		cur = cur.Add(33 * time.Millisecond)
		m.advance(cur)
	}
	if !m.settled() {
		t.Fatalf("dormant mascot did not settle: blink=%v yaw=%+v open=%+v", m.blinkPhase, m.yaw, m.open)
	}
	if m.eyeX.t != 0 || m.eyeY.t != 0 || m.open.t != 1 {
		t.Fatalf("dormant mascot not neutral: eyes=(%.2f,%.2f) open.t=%.2f", m.eyeX.t, m.eyeY.t, m.open.t)
	}
	// Long after the nextBlink deadline, dormant mascot remains settled (0 FPS).
	cur = cur.Add(30 * time.Second)
	m.advance(cur)
	if !m.settled() {
		t.Fatalf("dormant mascot woke spontaneously after 30s: blink=%v", m.blinkPhase)
	}

	// Full sbMascot view check: unfocused idle and focused idle past
	// mascotIdleSleep both stop advancing (no AnimationFrameRate, no After wakes).
	a, _ := liveApp()
	a.sidebarShown = true
	tt := ui.NewTester(func(c *ui.Context) {
		a.sbMascot(c, a.palette(c), false, false, sbMascotSize)
	}, 100, 100)
	tt.SetFocused(false)
	tt.Frame()
	// Let any initial settling finish, then verify 0 painter wakes over 30s unfocused.
	tt.Advance(2 * time.Second)
	lastUnfocused := a.sb.pers.mascot.last
	tt.Advance(30 * time.Second)
	if got := a.sb.pers.mascot.last; !got.Equal(lastUnfocused) || tt.FramePending() {
		t.Fatalf("unfocused idle sbMascot woke during 30s (last %v -> %v, pending=%v), want true 0 FPS", lastUnfocused, got, tt.FramePending())
	}

	// Regaining focus wakes her: Painter.After fires within 6s.
	tt.SetFocused(true)
	tt.Frame()
	lastFocus := a.sb.pers.mascot.last
	tt.Advance(6 * time.Second)
	if got := a.sb.pers.mascot.last; !got.After(lastFocus) {
		t.Fatalf("re-focused sbMascot did not wake within 6s (last stayed %v)", got)
	}
	// Past mascotIdleSleep, focused idle settles and stops waking over 30s.
	tt.Advance(mascotIdleSleep + 3*time.Second)
	lastIdle := a.sb.pers.mascot.last
	tt.Advance(30 * time.Second)
	if got := a.sb.pers.mascot.last; !got.Equal(lastIdle) || tt.FramePending() {
		t.Fatalf("focused idle sbMascot past mascotIdleSleep woke during 30s (last %v -> %v, pending=%v), want true 0 FPS", lastIdle, got, tt.FramePending())
	}
}

// TestMascotDrawsOnlyWhatShows (Discord: ACAne0320): her window drew 30
// frames a second for motion under half a pixel. The smile after a turn
// ends with no rebuild of the view, the pointer resting on her draws only
// her blinks, and awake at rest she draws her blinks, not glances.
func TestMascotDrawsOnlyWhatShows(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	working, hovered := true, false
	tt := ui.NewTester(func(c *ui.Context) {
		a.sbMascot(c, a.palette(c), working, hovered, sbMascotSize)
	}, 100, 100)
	// frames she draws in d: each advances her clock.
	drawn := func(d time.Duration) int {
		n := 0
		last := a.sb.pers.mascot.last
		for range int(d / (10 * time.Millisecond)) {
			tt.Advance(10 * time.Millisecond)
			if l := a.sb.pers.mascot.last; !l.Equal(last) {
				n, last = n+1, l
			}
		}
		return n
	}
	tt.SetFocused(false)
	tt.Frame()
	if n := drawn(time.Second); n < 20 {
		t.Fatalf("working: %d frames in 1s, want her thinking at 30", n)
	}
	// The turn ends: one rebuild, then frames that only paint.
	working = false
	tt.Frame()
	tt.Advance(6 * time.Second)
	if tt.FramePending() {
		t.Fatal("6s after a turn ended she still draws: the smile never ended")
	}
	if n := drawn(10 * time.Second); n != 0 {
		t.Fatalf("unfocused, at rest: %d frames in 10s, want none", n)
	}

	// The pointer on her, the window focused: blinks, a few frames each.
	hovered = true
	tt.SetFocused(true)
	tt.Frame()
	n := drawn(10 * time.Second)
	if n > 90 {
		t.Fatalf("pointer on her: %d frames in 10s, want her blinks' alone (was 300)", n)
	}
	if n == 0 {
		t.Fatal("pointer on her: no blink in 10s")
	}
	m := a.sb.pers.mascot
	if math.Abs(m.eyeX.v) > 0.01 || math.Abs(m.yaw.v) > 0.01 {
		t.Fatalf("at rest she glanced: eyeX %.3f yaw %.3f", m.eyeX.v, m.yaw.v)
	}
}
