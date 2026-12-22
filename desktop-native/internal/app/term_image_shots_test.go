package app

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Images a program shows in the dock's terminal draw: Sixel, iTerm2's
// inline file and Kitty's, each where its cells are.
func TestTermImageShots(t *testing.T) {
	a, _ := liveApp()
	a.sidebarShown = true
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1"
	s.open, s.contentVisible = true, true
	s.tab = artTabTerminal
	s.term.threadID = "t1"
	ss := &artTermSession{id: "s1", name: "Terminal 1", vt: newVT(100, 24), status: artTermConnected}
	s.term.sessions = []*artTermSession{ss}
	s.term.active = "s1"
	tt := ui.NewTester(a.View, 1280, 760)
	frames := func() {
		for range 4 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
	}
	frames() // the view gives the emulator its cell size
	if ss.vt.cellW <= 0 || ss.vt.cellH <= 0 {
		t.Fatalf("cell size not given: %v×%v", ss.vt.cellW, ss.vt.cellH)
	}
	var out bytes.Buffer
	out.WriteString("$ img2sixel red.png\r\n" + sixelBlock(120, 60) + "\r\n")
	out.WriteString("$ imgcat green.png\r\n\x1b]1337;File=inline=1:" + testPNG64(t, 120, 60, color.NRGBA{0, 255, 0, 255}) + "\x07\r\n")
	out.WriteString("$ kitten icat blue.png\r\n" + kittyCmds("a=T,f=32,s=120,v=60,q=2", bytes.Repeat([]byte{0, 0, 255, 255}, 120*60)) + "\r\n$ ")
	ss.vt.Write(out.Bytes())
	frames()
	img := tt.Image()
	b := img.Bounds()
	var red, green, blue int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			switch {
			case c.R > 230 && c.G < 30 && c.B < 30:
				red++
			case c.G > 230 && c.R < 30 && c.B < 30:
				green++
			case c.B > 230 && c.R < 30 && c.G < 30:
				blue++
			}
		}
	}
	// Each is 120×60 of the screen's pixels (Sixel, Kitty) or points
	// (iTerm2): at least that many points' worth shows.
	for name, n := range map[string]int{"sixel (red)": red, "iTerm2 (green)": green, "kitty (blue)": blue} {
		if n < 120*60*9/10 {
			t.Errorf("%s: %d pixels", name, n)
		}
	}
	if dir := os.Getenv("ALMA_TERM_SHOTS"); dir != "" {
		if f, err := os.Create(dir + "/term-images.png"); err == nil {
			_ = png.Encode(f, img)
			f.Close()
		}
	}
}
