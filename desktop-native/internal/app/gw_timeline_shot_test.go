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
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A Gallery whose months are uneven — a few pictures in some, hundreds in
// others — keeps its rail labels apart, each beside its notch.
func TestGwTimelineUneven(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()
	// Pictures per month, newest first from December 2026.
	counts := []int{40, 0, 0, 0, 6, 12, 0, 0, 8, 0, 9, 260, 0, 30, 180, 20, 0, 40, 0, 0, 0, 0, 0, 0, 60}
	var imgs []api.GwImage
	for m, n := range counts {
		for k := range n {
			at := time.Date(2026, time.Month(12-m), 20-k%18, 12, 0, 0, 0, time.Local)
			w, h := 1600.0, 1000.0+float64(len(imgs)%3)*300
			imgs = append(imgs, api.GwImage{ID: fmt.Sprintf("u%d-0", len(imgs)), MediaType: "image/png", URL: fmt.Sprintf("%s/%d.png", srv.URL, len(imgs)),
				Width: &w, Height: &h, CreatedAt: at.UTC().Format(time.RFC3339Nano)})
		}
	}
	for _, dark := range []bool{true, false} {
		a := New()
		a.client = api.NewClient(srv.URL)
		g := &a.gw().gal
		g.images, g.total, g.hasMore = imgs, len(imgs), false
		gt := ui.NewTester(a.gwGalleryView, 1200, 800)
		gt.SetDark(dark)
		gt.Frame()
		gt.Frame()
		if !gt.HasText("2025") || !gt.HasText("2026") || !gt.HasText("2024") {
			t.Fatalf("dark=%v: years missing: %q", dark, gt.Texts())
		}
		var ys []float32
		for _, s := range []string{"2026", "2025", "2024", "Aug", "Jul", "Mar", "Jan", "Dec", "Nov", "Oct", "Sep", "Jun", "May", "Apr", "Feb"} {
			for _, b := range gt.FindAll(s) {
				if b.X > 1100 {
					ys = append(ys, b.Y)
				}
			}
		}
		for i := range ys {
			for j := range ys[:i] {
				if d := ys[i] - ys[j]; d < 20 && d > -20 {
					t.Fatalf("dark=%v: rail labels %v and %v crowd each other", dark, ys[i], ys[j])
				}
			}
		}
		if dir := os.Getenv("ALMA_GW_SHOTS"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, gt.Image())
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("gw-timeline-uneven-dark%v.png", dark)), b.Bytes(), 0o644)
		}
		a.Close()
	}
}
