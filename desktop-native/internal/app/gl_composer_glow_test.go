package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func glPNG(t *testing.T, im *image.RGBA) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestGlComposerEdge: while streaming, the composer's edge carries the
// accent arc, which moves round as time goes; idle, it holds still.
func TestGlComposerEdge(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := theme.For(dark)
		streaming := true
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Size(700, 200).Padding(40).Background(p.Background).Children(func() {
				form := ui.Column(c).Height(110).Radius(18.875).Border(1, p.Border).Background(p.Background)
				glComposerEdge(c, form, p, streaming)
			})
		}, 700, 200)
		tt.Advance(100 * time.Millisecond)
		a := glPNG(t, tt.Image())
		tt.Advance(1000 * time.Millisecond)
		b := glPNG(t, tt.Image())
		if bytes.Equal(a, b) {
			t.Fatalf("dark=%v: the arc did not move", dark)
		}
		if dir := os.Getenv("GL_SHOTS"); dir != "" {
			name := map[bool]string{false: "light", true: "dark"}[dark]
			_ = os.WriteFile(dir+"/gl-"+name+"-a.png", a, 0o644)
			_ = os.WriteFile(dir+"/gl-"+name+"-b.png", b, 0o644)
		}
		streaming = false
		tt.Advance(100 * time.Millisecond)
		c1 := glPNG(t, tt.Image())
		tt.Advance(1000 * time.Millisecond)
		if !bytes.Equal(c1, glPNG(t, tt.Image())) {
			t.Fatalf("dark=%v: the idle edge still moves", dark)
		}
	}
}
