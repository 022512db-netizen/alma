package app

import (
	"bytes"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestAmbientPaintsAlone: the working dots, the thinking title's pulse,
// the alive avatar's breathe and the indicators' animate-pulse move by painting alone while the window
// is focused, building nothing; behind another app they hold still and
// ask for nothing; refocused they go on.
func TestAmbientPaintsAlone(t *testing.T) {
	p := theme.Light()
	const id = "deskanim-title"
	m1TitleGenerating(id, true)
	t.Cleanup(func() { m1TitleGenerating(id, false) })
	for _, tc := range []struct {
		name string
		view func(c *ui.Context)
	}{
		{"dots", func(c *ui.Context) { tkWorkingDots(c, p.Foreground) }},
		{"title", func(c *ui.Context) {
			tt := ui.Text(c, m1TitleText(c, id, "Refactor")).FontSize(textSm).FontWeight(500).TextColor(p.Foreground)
			m1TitleDecorate(c, p, tt, id, "Refactor", true, false)
		}},
		{"breathe", func(c *ui.Context) {
			b := ui.Box(c).Size(20, 20).Radius(10).Background(p.Muted)
			m1AvatarBreathe(c, b, p.Background, false)
		}},
		{"indpulse", func(c *ui.Context) { // the goal/loop/plan indicators' dot
			cvIndPulse(c, ui.Box(c).Size(8, 8).Radius(4).Background(p.Foreground))
		}},
		{"tkclock", func(c *ui.Context) { // a Task waiting for approval
			tkTaskBadge(c, p, "approval-requested", false, false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			builds := 0
			tt := ui.NewTester(func(c *ui.Context) {
				builds++
				ui.Box(c).Padding(12).Background(p.Background).Children(func() { tc.view(c) })
			}, 120, 48)
			tt.SetScale(2)
			tt.SetRefreshRate(120)
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
			moves := func() bool {
				var a, b bytes.Buffer
				_ = png.Encode(&a, tt.Image())
				tt.Advance(100 * time.Millisecond)
				_ = png.Encode(&b, tt.Image())
				return !bytes.Equal(a.Bytes(), b.Bytes())
			}
			builds = 0
			tt.Advance(time.Second)
			if builds != 0 {
				t.Errorf("focused: %d builds in 1s, want 0", builds)
			}
			if !moves() {
				t.Error("focused: it stood still")
			}
			tt.SetFocused(false)
			tt.Advance(50 * time.Millisecond)
			builds = 0
			tt.Advance(2 * time.Second)
			if builds != 0 || tt.FramePending() {
				t.Errorf("background: %d builds in 2s, pending %v; want none", builds, tt.FramePending())
			}
			if moves() {
				t.Error("background: it still moves")
			}
			tt.SetFocused(true)
			tt.Advance(50 * time.Millisecond)
			if !moves() {
				t.Error("refocused: it did not go on")
			}
		})
	}
}

// TestAmbientPaintsAsBuilt: painted at paint time, the working dots show
// the same pixels as the boxes they were built as, and the breathe the
// same but on the avatar's antialiased rim (painted after its background
// rather than before, by at most 8 levels in 255).
func TestAmbientPaintsAsBuilt(t *testing.T) {
	p := theme.Light()
	shot := func(view func(c *ui.Context)) []byte {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Padding(12).Background(p.Background).Children(func() { view(c) })
		}, 64, 48)
		tt.SetScale(2)
		tt.Frame()
		return tt.Image().Pix
	}
	for _, at := range []float32{0, .03, .1, .2, .4, .66, .9} {
		built := shot(func(c *ui.Context) { // tkWorkingDots as it was built
			ui.Column(c).Gap(1.5).Shrink(0).Children(func() {
				for row := 0; row < 4; row++ {
					ui.Row(c).Gap(1.5).Children(func() {
						for col := 0; col < 2; col++ {
							ph := at - float32(col*4+row)*0.125
							for ph < 0 {
								ph++
							}
							ui.Box(c).Size(2, 2).Radius(.5).Background(p.Foreground.Alpha(tkDotOpacity(ph)))
						}
					})
				}
			})
		})
		painted := shot(func(c *ui.Context) {
			ui.Box(c).Size(5.5, 12.5).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) { tkPaintDots(pt, r, p.Foreground, at) })
		})
		if !bytes.Equal(built, painted) {
			t.Errorf("dots at %v: painted otherwise than built", at)
		}
		spread, alpha := m1BreatheAt(at)
		built = shot(func(c *ui.Context) {
			ui.Box(c).Size(20, 20).Radius(10).Background(p.Muted).Shadow(0, 0, 0, 2, p.Background).Shadow(0, 0, 0, spread, ui.RGBA(148, 163, 184, alpha))
		})
		painted = shot(func(c *ui.Context) {
			ui.Box(c).Size(20, 20).Radius(10).Background(p.Muted).Shadow(0, 0, 0, 2, p.Background).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Shadow(r, 10, 0, 0, 0, spread, ui.RGBA(148, 163, 184, alpha))
			})
		})
		most := 0
		for i := range built {
			d := int(built[i]) - int(painted[i])
			most = max(most, d, -d)
		}
		if most > 8 {
			t.Errorf("breathe at %v: painted otherwise than built, by %d levels", at, most)
		}
	}
}
