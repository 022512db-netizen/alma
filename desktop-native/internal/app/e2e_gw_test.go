//go:build e2e

package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// gwTestPNG is a w×h gradient with a disc, so the shots show the fit.
func gwTestPNG(w, h int, hue int) string {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r := uint8((x*255/w + hue) % 256)
			g := uint8((y*255/h + hue/2) % 256)
			b := uint8((hue * 3) % 256)
			dx, dy := x-w/2, y-h/2
			if dx*dx+dy*dy < (min(w, h)/4)*(min(w, h)/4) {
				r, g, b = 250, 250, 245
			}
			img.Set(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// TestE2EGw shoots the Gallery window (loading, empty, grid, hover) and
// the Lightbox (image, zoomed, annotate with marks) in both schemes.
func TestE2EGw(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	req("PUT", "/api/settings", map[string]any{"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })

	gt := ui.NewTester(a.gwGalleryView, 1200, 800)
	gt.SetScale(2)
	lt := ui.NewTester(a.gwLightboxView, 1000, 700)
	lt.SetScale(2)
	settle := func(x *ui.Tester, d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			x.Advance(8 * time.Millisecond)
			x.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	g := &a.gw().gal

	// Loading and empty, before any image exists.
	for _, scheme := range []string{"light", "dark"} {
		gt.SetDark(scheme == "dark")
		*g = gwGal{loading: true, hasMore: true, gen: g.gen + 1}
		settle(gt, 200*time.Millisecond)
		shot(t, gt, scheme+"-gw-gal-1-loading")
		a.gwGalleryFetch(0, false)
		p.until(t, "gallery empty", 10*time.Second, gt, func() bool { return !g.loading })
		settle(gt, 300*time.Millisecond)
		shot(t, gt, scheme+"-gw-gal-2-empty")
	}

	// Seed: a thread whose assistant message carries images.
	th := req("POST", "/api/threads", map[string]any{"title": "Poster drafts"})
	tid, _ := th["id"].(string)
	if tid == "" {
		if d, ok := th["thread"].(map[string]any); ok {
			tid, _ = d["id"].(string)
		}
	}
	if tid == "" {
		t.Fatalf("no thread: %v", th)
	}
	sizes := [][2]int{{640, 480}, {480, 640}, {600, 600}, {800, 400}, {400, 700}, {640, 360}, {500, 500}, {360, 640}, {720, 480}}
	parts := []any{map[string]any{"type": "text", "text": "Here are the drafts."}}
	for i, s := range sizes {
		parts = append(parts, map[string]any{"type": "file", "mediaType": "image/png", "filename": "draft.png", "url": gwTestPNG(s[0], s[1], i*37)})
	}
	req("POST", "/api/threads/"+tid+"/inject-test-message", map[string]any{"role": "assistant", "parts": parts})
	deadline := time.Now().Add(15 * time.Second)
	for {
		g.gen++
		g.busy = false
		a.gwGalleryFetch(0, false)
		p.until(t, "gallery fetch", 10*time.Second, gt, func() bool { return !g.busy })
		if len(g.images) >= len(sizes) || time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(g.images) == 0 {
		t.Fatalf("gallery stayed empty")
	}

	for _, scheme := range []string{"light", "dark"} {
		gt.SetDark(scheme == "dark")
		lt.SetDark(scheme == "dark")
		gt.Move(1190, 790)
		settle(gt, 2500*time.Millisecond)
		shot(t, gt, scheme+"-gw-gal-3-grid")
		gt.Move(130, 160)
		settle(gt, 500*time.Millisecond)
		shot(t, gt, scheme+"-gw-gal-4-hover")

		a.gwOpenLightboxFull(g.images, 1, g.total, g.hasMore, false)
		lb := &a.gw().lb
		lt.Move(500, 690)
		settle(lt, 2000*time.Millisecond)
		shot(t, lt, scheme+"-gw-lb-1-image")
		lt.Move(40, 350)
		settle(lt, 400*time.Millisecond)
		shot(t, lt, scheme+"-gw-lb-2-prev-hover")
		lb.scale = 2
		settle(lt, 400*time.Millisecond)
		shot(t, lt, scheme+"-gw-lb-3-zoomed")
		lb.scale = 1

		lb.annotate = true
		settle(lt, 400*time.Millisecond)
		shot(t, lt, scheme+"-gw-lb-4-annotate-empty")
		if an := lb.anno; an != nil {
			an.regions = []*gwRegion{
				{id: 1, tool: "rect", color: "#ef4444", pts: [][2]float32{{0.1, 0.12}, {0.45, 0.4}}, label: "Make the sky warmer"},
				{id: 2, tool: "ellipse", color: "#06b6d4", pts: [][2]float32{{0.55, 0.5}, {0.85, 0.75}}},
				{id: 3, tool: "arrow", color: "#f59e0b", pts: [][2]float32{{0.2, 0.8}, {0.45, 0.6}}, label: "Move this up"},
				{id: 4, tool: "brush", color: "#ffffff", pts: [][2]float32{{0.6, 0.15}, {0.65, 0.2}, {0.7, 0.18}, {0.78, 0.25}, {0.85, 0.2}}},
			}
			an.nextID = 4
			an.sel = 2
			an.note = "Keep the layout"
			an.renumber()
			lt.Move(500, 10)
			settle(lt, 600*time.Millisecond)
			shot(t, lt, scheme+"-gw-lb-5-annotate-marks")
			// The flattened PNG, as Apply would upload it.
			if pic := a.gwFull(an.url); pic != nil && pic.data != nil && scheme == "light" {
				rs := make([]gwRegion, len(an.regions))
				for i, r := range an.regions {
					rs[i] = *r
				}
				out, err := gwFlatten(pic.data, an, rs)
				if err != nil {
					t.Errorf("flatten: %v", err)
				} else if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
					_ = os.WriteFile(dir+"/light-gw-lb-6-flattened.png", out, 0o644)
				}
				t.Logf("instruction:\n%s", gwEditInstruction(rs, an.note, "/tmp/x.png"))
			}
		}
		lb.annotate = false
		lb.anno = nil
	}
}
