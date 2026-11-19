package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// shareScene opens the Share window headless on a conversation of n turns
// and draws its preview at once, without the 400ms debounce.
func shareScene(t *testing.T, turns int) (*App, *qwShare) {
	t.Helper()
	a, ts := liveApp()
	q := strings.Repeat("How do I make the build reproducible across machines without pinning every tool by hand? ", 2)
	r := strings.Repeat("Pin the toolchain in one place and let the build read it from there. ", 6)
	for i := 0; i < turns; i++ {
		ts.data.Messages = append(ts.data.Messages,
			mustMsg(fmt.Sprintf("u%d", i), "user", q, 2*i),
			mustMsg(fmt.Sprintf("a%d", i), "assistant", r, 2*i+1))
	}
	a.qwShareOpen("t1")
	s := a.qw.share
	if s == nil || s.count() != 2*turns {
		t.Fatalf("share not opened: %+v", s)
	}
	img, h := a.qwShareRender(s, 1)
	s.img, s.bmpW, s.bmpH, s.bmp = img, qwShareExportW, float32(h), ui.NewBitmap(img)
	s.sig = s.signature()
	return a, s
}

func shareShot(t *testing.T, img *image.RGBA, name string) {
	dir := os.Getenv("ALMA_SHARE_SHOTS")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shareRowsBitmap is a stand-in export of w x h whose pixels name their
// row: R the row mod 256, G 40 per 256 rows, B 200.
func shareRowsBitmap(w, h int) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := color.RGBA{uint8(y % 256), uint8(y / 256 * 40), 200, 255}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return ui.NewBitmap(img)
}

// shareRowAt reads which row of shareRowsBitmap the window shows at
// (x, y) DIPs; -1 where it shows something else.
func shareRowAt(tt *ui.Tester, x, y float32) int {
	px := tt.Image().RGBAAt(int(x*2), int(y*2))
	if px.B < 190 || px.B > 210 || px.G%40 > 3 && px.G%40 < 37 {
		return -1
	}
	return int(px.R) + (int(px.G)+20)/40*256
}

// TestSharePreviewScrollsToBottom: a conversation taller than the preview
// can be scrolled to its last line and back to its first, at the initial
// zoom and zoomed in, by scrolling and by dragging, and a bare scroll pans
// rather than zooms. The image was laid out from the wrapper's top while
// its pan counted from the centre and was kept to the wrapper's size, so
// the bottom of a long export was out of reach, and further out the more
// it was zoomed.
func TestSharePreviewScrollsToBottom(t *testing.T) {
	a, s := shareScene(t, 8)
	rows := int(s.bmpH)
	s.bmp = shareRowsBitmap(int(s.bmpW), rows)
	tt := ui.NewTester(a.qwShareView, 900, 700)
	tt.SetScale(2)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if s.sz.bh <= 0 || s.bmpH*qwShareInitZoom <= s.sz.bh {
		t.Fatalf("scene not taller than the preview: image %v, wrapper %v", s.bmpH, s.sz.bh)
	}
	hint, ok := tt.Find("Preview")
	if !ok {
		t.Fatal("no Preview label")
	}
	boxTop := hint.Y + hint.H + 6.5
	boxBottom := boxTop + s.sz.bh
	px, py := float32(450), boxTop+s.sz.bh/2
	settle := func() {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	scrollBy := func(dy float32) {
		for i := 0; i < 400; i++ {
			tt.Scroll(px, py, 0, dy)
		}
		settle()
	}
	atBottom := func(how string) {
		t.Helper()
		got := shareRowAt(tt, px, boxBottom-4)
		if want := rows - int(4/s.sz.z) - 8; got < want {
			t.Errorf("%s at zoom %v: the preview's bottom shows row %d of %d, want ≥ %d", how, s.zoom, got, rows, want)
		}
	}
	for _, zoom := range []float32{qwShareInitZoom, 2} {
		if zoom != qwShareInitZoom {
			for i := 0; i < 20 && s.zoom < zoom; i++ {
				tt.Pinch(px, py, 1.5)
			}
			settle()
			if s.zoom < zoom-0.01 {
				t.Fatalf("pinch did not zoom: %v", s.zoom)
			}
		}
		z := s.zoom
		scrollBy(40)
		if s.zoom != z {
			t.Fatalf("a bare scroll zoomed: %v → %v", z, s.zoom)
		}
		atBottom("scrolled down")
		scrollBy(-40)
		got := -1 // the first row shown from the top
		for y := boxTop + 4; y < boxBottom && got < 0; y++ {
			got = shareRowAt(tt, px, y)
		}
		if want := int(4/s.sz.z) + 8; got < 0 || got > want {
			t.Errorf("scrolled up at zoom %v: the first row shown is %d, want ≤ %d", z, got, want)
		}
	}
	// Dragging reaches the bottom too, and the release keeps it there.
	tt.Press(px, py)
	for i := 1; i <= 60; i++ {
		tt.Move(px, py-float32(i)*60)
		tt.Advance(16 * time.Millisecond)
	}
	tt.Release(px, py-60*60)
	tt.Advance(1500 * time.Millisecond)
	tt.Frame()
	atBottom("dragged up")
}

// TestSharePreviewFitsShortWindow: at the window's minimum size the
// preview keeps a usable height and the buttons stay in the window, under
// the preview rather than over it.
func TestSharePreviewFitsShortWindow(t *testing.T) {
	for _, size := range [][2]int{{900, 700}, {600, 500}} {
		a, s := shareScene(t, 4)
		tt := ui.NewTester(a.qwShareView, size[0], size[1])
		tt.SetScale(2)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		save, ok := tt.Find("Save as PNG")
		if !ok {
			t.Fatal("no Save as PNG")
		}
		if save.Y+save.H > float32(size[1]) {
			t.Errorf("%v: Save as PNG ends at %v, below the window", size, save.Y+save.H)
		}
		hint, _ := tt.Find("Preview")
		boxBottom := hint.Y + hint.H + 6.5 + s.sz.bh
		if boxBottom > save.Y {
			t.Errorf("%v: the buttons cover the preview's bottom (%v > %v)", size, boxBottom, save.Y)
		}
		if s.sz.bh < 100 {
			t.Errorf("%v: preview only %v tall", size, s.sz.bh)
		}
		shareShot(t, tt.Image(), fmt.Sprintf("share-window-%dx%d", size[0], size[1]))
		for i := 0; i < 200; i++ {
			tt.Scroll(float32(size[0])/2, hint.Y+hint.H+6.5+s.sz.bh/2, 0, 40)
		}
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		shareShot(t, tt.Image(), fmt.Sprintf("share-window-%dx%d-bottom", size[0], size[1]))
	}
}

// TestShareExportSpacesMessages: in the exported image the question's
// bubble and the reply under it have the chat's space between them; they
// used to touch.
func TestShareExportSpacesMessages(t *testing.T) {
	a, s := shareScene(t, 2)
	s.header = false
	img, _ := a.qwShareRender(s, 1)
	shareShot(t, img, "share-export")
	bg := img.RGBAAt(4, 4)
	x := 400 // inside the wide user bubble and the full-width reply
	var runs [][2]int
	in := false
	for y := 0; y < img.Bounds().Dy(); y++ {
		on := img.RGBAAt(x, y) != bg
		switch {
		case on && !in:
			runs = append(runs, [2]int{y, y})
		case on:
			runs[len(runs)-1][1] = y
		}
		in = on
	}
	if len(runs) < 4 {
		t.Fatalf("want 4 bubbles down x=%d, got runs %v", x, runs)
	}
	for i := 0; i < 3; i++ {
		if gap := runs[i+1][0] - runs[i][1] - 1; gap < 10 {
			t.Errorf("message %d and %d are %dpx apart, want the gap of %v", i, i+1, gap, qwShareMsgGap)
		}
	}
}
