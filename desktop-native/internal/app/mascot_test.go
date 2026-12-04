package app

import (
	"image"
	"image/png"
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
