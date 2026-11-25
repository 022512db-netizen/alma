package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/egoist/mygo"
)

// TestBpPipCapturableNeedsACommittedPage: the PiP mirror takes no frame
// from a tab whose web view has not shown a page yet. WebKit snapshots
// such a view (a fresh agent tab still connecting) as solid white, and the
// panel came up as a blank white window (Discord: Lifesign).
func TestBpPipCapturableNeedsACommittedPage(t *testing.T) {
	if bpPipCapturable(nil) {
		t.Fatal("no tab: capturable")
	}
	tab := &bpTab{id: "t1", url: "https://example.com/"}
	if bpPipCapturable(tab) {
		t.Fatal("a tab without a view: capturable")
	}
	tab.view = &mygo.WebView{}
	if bpPipCapturable(tab) {
		t.Fatal("a view whose first page has not committed: capturable (WebKit snapshots it white)")
	}
	tab.painted = true
	if !bpPipCapturable(tab) {
		t.Fatal("a view showing its page: not capturable")
	}
	tab.view = nil // bpDropView without the Destroy of a fake view
	(&App{}).bpDropView(tab)
	if tab.painted {
		t.Fatal("a dropped view still counts as painted: the next view would mirror white")
	}
}

// TestBpPipBlankFrameIsNoFrame: a snapshot of one flat colour (a page
// committed but not painted yet, which WebKit snapshots solid white) does
// not become the panel's frame, so it never comes up as a blank white
// window (Discord: Lifesign); a page with anything on it does.
func TestBpPipBlankFrameIsNoFrame(t *testing.T) {
	white := image.NewRGBA(image.Rect(0, 0, 760, 500))
	draw.Draw(white, white.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	// Through PNG, as CapturePage hands it over.
	var buf bytes.Buffer
	if err := png.Encode(&buf, white); err != nil {
		t.Fatal(err)
	}
	m, _, err := image.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !bpPipBlankFrame(m) {
		t.Fatalf("a solid white snapshot (%T) is a frame", m)
	}
	if !bpPipBlankFrame(image.NewRGBA(image.Rect(0, 0, 0, 0))) {
		t.Fatal("an empty snapshot is a frame")
	}
	// One short dark line, as a line of text: a page with content.
	text := image.NewRGBA(white.Bounds())
	draw.Draw(text, text.Bounds(), white, image.Point{}, draw.Src)
	for x := 300; x < 304; x++ {
		text.Set(x, 241, color.Black)
	}
	if bpPipBlankFrame(text) {
		t.Fatal("a white page with a line of text is blank")
	}
	gray := image.NewGray(image.Rect(0, 0, 40, 40))
	gray.Set(20, 20, color.Gray{Y: 10})
	if bpPipBlankFrame(gray) {
		t.Fatal("a grey image with a dark dot is blank (generic path)")
	}
}
