package app

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

func sbMaxChroma(img *image.RGBA, r ui.Rect, scale float32) int {
	b := image.Rect(int(r.X*scale), int(r.Y*scale), int((r.X+r.W)*scale), int((r.Y+r.H)*scale)).Intersect(img.Bounds())
	best := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			hi := max(int(c.R), max(int(c.G), int(c.B)))
			lo := min(int(c.R), min(int(c.G), int(c.B)))
			if d := hi - lo; d > best {
				best = d
			}
		}
	}
	return best
}

func sbInkRange(img *image.RGBA, r ui.Rect, scale float32) float64 {
	b := image.Rect(int(r.X*scale), int(r.Y*scale), int((r.X+r.W)*scale), int((r.Y+r.H)*scale)).Intersect(img.Bounds())
	lo, hi := 1.0, 0.0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			l := (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
			lo, hi = min(lo, l), max(hi, l)
		}
	}
	return max(hi-lo, 0)
}

// TestSbLampPreservesEmojiColor verifies that hovering a sidebar row lights
// its title text with the torch gradient while keeping color emoji glyphs in
// their original colors (regression for ColorEffect turning hovered emoji
// monochrome).
func TestSbLampPreservesEmojiColor(t *testing.T) {
	for _, dark := range []bool{true, false} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			a := &App{}
			p := theme.Light()
			if dark {
				p = theme.Dark()
			}
			const title = "🐦 MMMMMMMM MMMMMMMM"
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Size(280, 60).Background(p.Sidebar).Padding(12).Children(func() {
					row := ui.ButtonBase(c.Key("row-emoji")).FillWidth().Height(32).Padding(0, 8).AlignItems(ui.Center).Label(title)
					fg := mgCtlFg(p)
					row.Children(func() {
						txt := ui.Text(c, title).Grow(1).MinWidth(0).FontSize(13).LineHeight(1.4).TextColor(fg).MaxLines(1).Ellipsis("…")
						a.sbLamp(c, p, row, txt, "row-emoji", fg, false)
					})
				})
			}, 280, 60)
			tt.SetDark(dark)
			tt.SetScale(2)
			tt.Frame()

			rowRect, ok := tt.Find(title)
			if !ok || rowRect.W < 100 {
				t.Fatalf("row not laid out: %+v", rowRect)
			}
			emojiBox := ui.Rect{X: rowRect.X + 4, Y: rowRect.Y, W: 28, H: rowRect.H}
			midBox := ui.Rect{X: rowRect.X + 70, Y: rowRect.Y, W: 50, H: rowRect.H}

			unhoveredChroma := sbMaxChroma(tt.Image(), emojiBox, 2)
			unhoveredInk := sbInkRange(tt.Image(), midBox, 2)
			if unhoveredChroma < 40 {
				t.Fatalf("expected unhovered emoji chroma >= 40, got %d", unhoveredChroma)
			}

			// Hover directly over the emoji first, then over the middle text.
			for _, tc := range []struct {
				label string
				px    float32
				check ui.Rect
			}{
				{"over-emoji", emojiBox.X + emojiBox.W/2, emojiBox},
				{"over-text", midBox.X + midBox.W/2, midBox},
			} {
				tt.Move(tc.px, rowRect.Y+rowRect.H/2)
				for range 30 {
					tt.Advance(17 * time.Millisecond)
				}
				sbLampsMu.Lock()
				st := sbLamps[a]["row-emoji"]
				sbLampsMu.Unlock()
				if st == nil || st.si < 0.95 {
					t.Fatalf("%s: expected row lamp active (si>=0.95), got %+v", tc.label, st)
				}
				hoveredChroma := sbMaxChroma(tt.Image(), emojiBox, 2)
				if hoveredChroma < unhoveredChroma-5 {
					t.Fatalf("%s: hovered emoji lost color: unhovered chroma=%d hovered chroma=%d", tc.label, unhoveredChroma, hoveredChroma)
				}
				if tc.label == "over-text" {
					hoveredInk := sbInkRange(tt.Image(), midBox, 2)
					if hoveredInk <= unhoveredInk+0.05 {
						t.Fatalf("%s: expected hovered title text to brighten under torch: unhovered=%.3f hovered=%.3f", tc.label, unhoveredInk, hoveredInk)
					}
				}
			}

			// Clean up map entry.
			sbLampsMu.Lock()
			delete(sbLamps, a)
			sbLampsMu.Unlock()
		})
	}
}
