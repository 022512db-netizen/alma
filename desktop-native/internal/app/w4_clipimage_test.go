package app

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/egoist/mygo/transfer"
)

// TestW4ClipImageSkipsUndecodable: a GTK copy offers image/xpm (and
// image/x-icon…) ahead of image/png; the paste must fall through to the
// PNG, not attach the XPM and fail.
func TestW4ClipImageSkipsUndecodable(t *testing.T) {
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	clip := map[transfer.Format][]byte{
		"image/xpm":    []byte("/* XPM */\nstatic char *x[] = {\"1 1 1 1\", \"a c #000000\", \"a\"};\n"),
		"image/x-icon": []byte("not an icon"),
		"image/jpeg":   jb.Bytes(),
		transfer.PNG:   []byte("png"),
	}
	read := func(f transfer.Format) ([]byte, error) { return clip[f], nil }
	cases := []struct {
		name    string
		formats []transfer.Format
		want    string // "" = the PNG path
	}{
		{"xpm-then-png", []transfer.Format{"text/plain", "image/xpm", "image/x-icon", transfer.PNG}, ""},
		{"xpm-then-jpeg", []transfer.Format{"image/xpm", "image/jpeg", transfer.PNG}, "image/jpeg"},
		{"jpeg-first", []transfer.Format{"image/jpeg", transfer.PNG}, "image/jpeg"},
		{"png-first", []transfer.Format{transfer.PNG, "image/jpeg"}, ""},
		{"xpm-only", []transfer.Format{"image/xpm"}, ""},
	}
	for _, c := range cases {
		mt, _, ok := w4ClipImage(c.formats, read)
		if ok != (c.want != "") || mt != c.want {
			t.Errorf("%s: got %q %v, want %q", c.name, mt, ok, c.want)
		}
	}
}
