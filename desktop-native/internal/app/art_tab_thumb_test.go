package app

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The dock's open-tab fill slides from the tab left to the one opened,
// rather than jumping to it.
func TestArtTabThumbSlides(t *testing.T) {
	a, tt := narrowApp(t, 1400, true)
	s := a.artS()
	from := s.tab
	if s.thumbFor != from || s.thumbSliding {
		t.Fatalf("thumb on %q (sliding %v), tab %q", s.thumbFor, s.thumbSliding, from)
	}
	target := "Terminal"
	if from == artTabTerminal {
		target = "Files"
	}
	if err := tt.Click(target); err != nil {
		t.Fatalf("%v; texts: %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Advance(artThumbSlide / 2)
	tt.Frame()
	if !s.thumbSliding || s.thumbFor != s.tab || s.tab == from {
		t.Fatalf("halfway: tab %q, thumb on %q, sliding %v", s.tab, s.thumbFor, s.thumbSliding)
	}
	artThumbShot(t, tt, "art-thumb-mid")
	for i := 0; i < 4; i++ {
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if s.thumbSliding {
		t.Fatal("still sliding after the slide's time")
	}
	artThumbShot(t, tt, "art-thumb-end")
}

func artThumbShot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	if dir == "" {
		return
	}
	var b bytes.Buffer
	png.Encode(&b, tt.Image())
	os.WriteFile(dir+"/"+name+".png", b.Bytes(), 0o644)
}
