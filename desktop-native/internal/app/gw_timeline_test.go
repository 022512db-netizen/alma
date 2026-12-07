package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The rail labels each year where it begins and as many months as fit
// between, with room around each; every month has a notch.
func TestGwTimelineLabels(t *testing.T) {
	var marks []gwTlMark
	ym := 2026*12 + 11 // December 2026
	for i := range 30 {
		marks = append(marks, gwTlMark{ym: ym - i, y: float32(i) * 1000})
	}
	labels, ticks := gwTlLabels(marks, 29000, 10, 300, 2026)
	if len(ticks) != len(marks) || len(labels) > len(marks) {
		t.Fatalf("%d labels, %d ticks for %d marks", len(labels), len(ticks), len(marks))
	}
	years := map[string]bool{}
	for i, l := range labels {
		if l.year {
			years[l.text] = true
		}
		for _, m := range labels[i+1:] {
			if d := l.y - m.y; d < gwTlLabel && d > -gwTlLabel {
				t.Fatalf("labels %q and %q overlap at %v, %v", l.text, m.text, l.y, m.y)
			}
		}
	}
	for _, y := range []string{"2026", "2025", "2024"} {
		if !years[y] {
			t.Fatalf("no label for %s: %+v", y, labels)
		}
	}
	// One year, this one: months only.
	labels, _ = gwTlLabels(marks[:6], 5000, 10, 300, 2026)
	for _, l := range labels {
		if l.year {
			t.Fatalf("year label %q when every picture is from this year", l.text)
		}
	}
}

// A long Gallery shows the timeline: hovering it names the month there,
// pressing it scrolls the grid there, and dragging follows the pointer.
func TestGwTimelineScrubs(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	a := New()
	defer a.Close()
	a.client = api.NewClient(srv.URL)
	g := &a.gw().gal
	const n = 1200
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	imgs := make([]api.GwImage, n)
	for i := range imgs {
		w, h := 1600.0, 1000.0+float64(i%3)*300
		imgs[i] = api.GwImage{ID: fmt.Sprintf("m%d-0", i), MediaType: "image/png", URL: srv.URL + "/" + strconv.Itoa(i) + ".png",
			Width: &w, Height: &h, CreatedAt: now.Add(-time.Duration(i) * 14 * time.Hour).UTC().Format(time.RFC3339Nano)}
	}
	g.images, g.total, g.hasMore = imgs, n, false
	gt := ui.NewTester(a.gwGalleryView, 1200, 800)
	gt.Frame()
	gt.Frame()
	if len(g.tl.marks) < 10 || g.sc.MaxY <= 0 {
		t.Fatalf("marks %d, maxY %v", len(g.tl.marks), g.sc.MaxY)
	}
	if !gt.HasText("2025") || !gt.HasText("2026") {
		t.Fatalf("no year labels on the rail: %q", gt.Texts())
	}
	rail, ok := gt.Find("2025")
	if !ok {
		t.Fatal("no 2025")
	}
	x := rail.X + rail.W/2
	top := 13 + wxGalTopGap()
	// Hover the middle of the rail: the bubble names a month.
	bounds := gt.Image().Bounds()
	scale := float32(bounds.Dx()) / 1200
	h := float32(bounds.Dy())/scale - wxGalHeadH - top - 13
	mid := wxGalHeadH + top + h/2
	gt.Move(x, mid)
	gt.Frame()
	if g.tl.text == "" || !gt.HasText(g.tl.text) {
		t.Fatalf("no month bubble on hover: %q (texts %q)", g.tl.text, gt.Texts())
	}
	shot := func(name string) {
		if dir := os.Getenv("ALMA_GW_SHOTS"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, gt.Image())
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
	}
	gt.Advance(300 * time.Millisecond)
	gt.Frame()
	shot("gw-timeline-hover.png")
	// Press there: the grid jumps to the middle.
	gt.Press(x, mid)
	gt.Frame()
	gt.Frame()
	if f := g.sc.Y / g.sc.MaxY; f < .4 || f > .6 {
		t.Fatalf("press mid-rail scrolled to %.2f of the way", f)
	}
	// Drag near the bottom: the grid follows.
	gt.Move(x, mid+h*.4)
	gt.Frame()
	gt.Frame()
	if f := g.sc.Y / g.sc.MaxY; f < .85 {
		t.Fatalf("drag to the bottom scrolled to %.2f of the way", f)
	}
	gt.Release(x, mid+h*.4)
	gt.Frame()
	shot("gw-timeline-dragged.png")
}
