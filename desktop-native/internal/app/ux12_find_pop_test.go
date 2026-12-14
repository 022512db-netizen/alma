package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Find marks every match, the current one orange, and the current one
// pops once when find moves onto another match (X: @JonahFu): it grows a
// little and settles, in under a quarter second. More letters typed on the
// same match don't pop it again, and with reduced motion it doesn't move.

// findMarkPixels counts the pixels of img in the color c, give or take.
func findMarkPixels(img *image.RGBA, c ui.Color) int {
	n := 0
	b := img.Bounds()
	near := func(x, y uint8) bool { d := int(x) - int(y); return d >= -6 && d <= 6 }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			o := img.PixOffset(x, y)
			p := img.Pix[o : o+4]
			if near(p[0], c.R) && near(p[1], c.G) && near(p[2], c.B) {
				n++
			}
		}
	}
	return n
}

// findMarkWidth is the width of the box around the pixels of img in the
// color c: a mark drawn bigger is wider, though its scaled letters may
// cover more of it.
func findMarkWidth(img *image.RGBA, c ui.Color) int {
	b := img.Bounds()
	x0, x1 := b.Max.X, b.Min.X-1
	near := func(x, y uint8) bool { d := int(x) - int(y); return d >= -6 && d <= 6 }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			o := img.PixOffset(x, y)
			p := img.Pix[o : o+4]
			if near(p[0], c.R) && near(p[1], c.G) && near(p[2], c.B) {
				x0, x1 = min(x0, x), max(x1, x)
			}
		}
	}
	return max(0, x1-x0+1)
}

func TestFindCurrentMatchPops(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a, ts := liveApp()
			a.handleEvent(ev("message_added", mustMsg("u0", "user", "Why is it slow?", 0)))
			a.handleEvent(ev("message_added", mustMsg("a0", "assistant",
				"The sidebar measures every row.\n\nCache the sidebar rows and it is fast again.\n\nThe sidebar was the slow part.", 1)))
			tt := ui.NewTester(a.View, 1200, 800)
			tt.SetDark(dark)
			frame := func() {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			for i := 0; i < 3; i++ {
				frame()
			}
			if !a.findKey(false) {
				t.Fatal("no find bar")
			}
			frame()
			frame()
			tt.Type("sideba")
			for i := 0; i < 30; i++ {
				frame()
			}
			if n := len(a.find.hits); n != 3 {
				t.Fatalf("hits = %d, want 3", n)
			}
			run := a.find.popRun
			if run == 0 {
				t.Fatal("the first match found did not pop")
			}
			// One more letter, the same match: no second pop.
			tt.Type("r")
			for i := 0; i < 30; i++ {
				frame()
			}
			if a.find.popRun != run {
				t.Fatalf("typing on the same match popped it again (%d -> %d)", run, a.find.popRun)
			}
			_, cur, _ := findColors(a.find.dark)
			rest := findMarkPixels(tt.Image(), cur)
			if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
				var buf bytes.Buffer
				_ = png.Encode(&buf, tt.Image())
				_ = os.WriteFile(dir+"/find-pop-"+map[bool]string{false: "light", true: "dark"}[dark]+".png", buf.Bytes(), 0o644)
			}
			if rest == 0 {
				t.Fatal("no current mark drawn")
			}
			// The next match: it pops, bigger for a moment, then as it was.
			a.findStep(ts, 1)
			tt.Frame()
			peak := 0
			var settled time.Duration
			for el := time.Duration(0); el < 400*time.Millisecond; el += 16 * time.Millisecond {
				frame()
				peak = max(peak, findMarkWidth(tt.Image(), cur))
				if settled == 0 && el > 100*time.Millisecond && !tt.FramePending() {
					settled = el
				}
			}
			end := findMarkWidth(tt.Image(), cur)
			if a.find.popRun != run+1 {
				t.Fatalf("stepping did not pop the match (run %d -> %d)", run, a.find.popRun)
			}
			t.Logf("current mark width: peak %d, end %d; settled at %v", peak, end, settled)
			if float64(peak) < float64(end)*1.05 {
				t.Fatalf("the current mark did not grow: peak %d, end %d", peak, end)
			}
			if settled == 0 || settled > 300*time.Millisecond {
				t.Fatalf("the pop kept going: settled at %v", settled)
			}

			// Reduced motion: the mark moves on, still.
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			frame()
			a.findStep(ts, 1)
			tt.Frame()
			still := -1
			for i := 0; i < 15; i++ {
				frame()
				n := findMarkWidth(tt.Image(), cur)
				if still >= 0 && n != still {
					t.Fatalf("with reduced motion the mark changed size: %d then %d", still, n)
				}
				still = n
			}
		})
	}
}
