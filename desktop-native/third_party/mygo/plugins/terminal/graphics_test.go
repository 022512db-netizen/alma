package terminal

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal/internal/vt"
)

// TestSixelAndITermImages checks, against libghostty-vt itself, that the
// images of Sixel and iTerm2 become images of the screen, where the
// program expects them, and that DA1 tells programs of Sixel.
func TestSixelAndITermImages(t *testing.T) {
	if err := Load(); err != nil {
		t.Skip(err)
	}
	var replies bytes.Buffer
	term, err := vt.NewTerminal(80, 24, vt.Effects{
		WritePTY: func(p []byte) { replies.Write(p) },
		Size:     func() (int, int, int, int) { return 80, 24, 10, 20 },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	term.Resize(80, 24, 10, 20)

	// DA1 tells of Sixel only while images are taken.
	term.Write([]byte("\x1b[c"))
	if r := replies.String(); strings.Contains(r, ";4") {
		t.Errorf("DA1 with images refused: %q", r)
	}
	term.SetImageLimit(320 << 20)
	replies.Reset()
	term.Write([]byte("\x1b[c"))
	if r := replies.String(); r != "\x1b[?62;22;4c" {
		t.Errorf("DA1 with images taken: %q", r)
	}
	replies.Reset()

	// A 20×48 sixel image at column 3 of row 1: three rows of 20 pixels.
	var six strings.Builder
	six.WriteString("ab\r\n   \x1bPq\"1;1;20;48#1;2;100;0;0")
	for i := range 8 {
		if i > 0 {
			six.WriteString("-")
		}
		six.WriteString("#1!20~")
	}
	six.WriteString("\x1b\\X")
	term.Write([]byte(six.String()))

	var ps []vt.Placement
	term.Placements(func(p vt.Placement) { ps = append(ps, p) })
	if len(ps) != 1 {
		t.Fatalf("%d placements", len(ps))
	}
	p := ps[0]
	if p.Col != 3 || p.Row != 1 || p.Width != 20 || p.Height != 48 || p.Cols != 2 || p.Rows != 3 {
		t.Errorf("sixel placement %+v", p)
	}
	img, ok := term.Image(p.ImageID)
	if !ok || img.Width != 20 || img.Height != 48 {
		t.Fatalf("sixel image %v %dx%d", ok, img.Width, img.Height)
	}
	if !bytes.Equal(img.Pixels[:4], []byte{255, 0, 0, 255}) {
		t.Errorf("sixel pixel %v", img.Pixels[:4])
	}
	// The cursor went to the image's last row, in its column, and the X
	// after it went there.
	if x, y := term.Cursor(); x != 4 || y != 3 {
		t.Errorf("cursor after the sixel image at %d,%d", x, y)
	}
	if replies.Len() != 0 {
		t.Errorf("answered the program: %q", replies.String())
	}

	// An iTerm2 image, 3 cells wide, after the X.
	src := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for i := range src.Pix {
		src.Pix[i] = 0xff
	}
	var b bytes.Buffer
	png.Encode(&b, src)
	term.Write([]byte("\x1b]1337;File=inline=1;width=3:" + base64.StdEncoding.EncodeToString(b.Bytes()) + "\x07Y"))
	ps = ps[:0]
	term.Placements(func(p vt.Placement) { ps = append(ps, p) })
	if len(ps) != 2 {
		t.Fatalf("%d placements after the iTerm2 image", len(ps))
	}
	var it vt.Placement
	for _, q := range ps {
		if q.ImageID != p.ImageID {
			it = q
		}
	}
	if it.Col != 4 || it.Row != 3 || it.Width != 30 || it.Height != 20 || it.Cols != 3 || it.Rows != 1 {
		t.Errorf("iTerm2 placement %+v (of %+v)", it, ps)
	}
	// The cursor goes after it, on its last row.
	if x, y := term.Cursor(); x != 8 || y != 3 {
		t.Errorf("cursor after the iTerm2 image at %d,%d", x, y)
	}
	if replies.Len() != 0 {
		t.Errorf("answered the program: %q", replies.String())
	}
}
