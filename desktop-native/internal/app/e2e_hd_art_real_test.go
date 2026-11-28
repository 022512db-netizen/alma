//go:build e2e && z3real

package app

// The herdr dock's Browser tab on a real engine: the page loads in a real
// web view (z3RealView, e2e_z3_real_test.go) laid out at the size the
// dock's page area has, and the shot is the dock's frame with that page
// where the window puts the view. Run with -tags 'e2e z3real'
// (E2E_TAGS in scripts/e2e.sh).

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"
)

func init() { hdArtBrowser = hdArtBrowserReal }

func hdArtBrowserReal(t *testing.T, e *hdcE2E, u, name string) {
	t.Helper()
	if z3RealView == nil {
		t.Fatal("no real web view")
	}
	a, tt := e.a, e.tt
	s := a.artS()
	w := a.bpWorkspace(s.wsID)
	tab := a.bpOpenURL(w, u, "user")
	tab.view = z3RealView // a.win is nil here, so bpEnsureView makes none
	defer func() { tab.view = nil }()
	tt.Frame() // state set from here asks for no frame
	e.idle(800 * time.Millisecond)
	tt.Frame()

	// Where the frame placed the view, in DIPs.
	W, H := float32(1280), float32(820)
	x0, y0, x1, y1 := W, H, float32(0), float32(0)
	for y := float32(0); y < H; y += 2 {
		for x := float32(0); x < W; x += 2 {
			if tt.WebViewAt(x, y) != nil {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+2), max(y1, y+2)
			}
		}
	}
	if x1 <= x0 || y1 <= y0 {
		t.Fatalf("the Browser tab placed no web view: %s", strings.Join(tt.Texts(), " | "))
	}
	// The page lays out at the dock's page area's size, in an iframe that
	// size at the view's top left: the view itself keeps its window's size.
	bw, bh := int(x1-x0), int(y1-y0)
	pg := z3RealView.Page()
	if err := pg.LoadURL(fmt.Sprintf("%sframe?w=%d&h=%d", u, bw, bh)); err != nil {
		t.Fatal(err)
	}
	dark := tt.Image().RGBAAt(4, 4).R < 80 // the window's background
	doc := `document.getElementById('f').contentDocument`
	for i := 0; ; i++ {
		if v, _ := pg.Eval(`(()=>{const d=` + doc + `;return !!d&&d.readyState==='complete'&&d.title+':'+d.defaultView.innerWidth})()`); v == fmt.Sprintf("Herdr dock page:%d", bw) {
			break
		} else if i > 100 {
			t.Fatalf("the page did not load at %dpx: %v", bw, v)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if dark {
		_, _ = pg.Eval(doc + `.documentElement.classList.add('dark');true`)
	}
	time.Sleep(400 * time.Millisecond) // painted
	tab.title = "Herdr dock page"
	tab.loaded, tab.loading = u, false
	tt.Frame()
	e.idle(600 * time.Millisecond)
	tt.Frame()

	raw, err := z3RealView.CapturePageScaled(2)
	if err != nil {
		t.Fatal(err)
	}
	full, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	sub, ok := full.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		t.Fatalf("capture %T", full)
	}
	pageImg := sub.SubImage(image.Rect(0, 0, bw*2, bh*2)) // the iframe
	frame := tt.Image()
	out := image.NewRGBA(frame.Bounds())
	draw.Draw(out, out.Bounds(), frame, image.Point{}, draw.Src)
	dst := image.Rect(int(x0*2), int(y0*2), int(x1*2), int(y1*2))
	xdraw.CatmullRom.Scale(out, dst, pageImg, pageImg.Bounds(), draw.Src, nil)
	if dir := os.Getenv("ALMA_E2E_SHOTS"); dir != "" {
		var buf bytes.Buffer
		if err := png.Encode(&buf, out); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(dir+"/"+name+".png", buf.Bytes(), 0o644)
	}
	t.Logf("browser: page %v at %v (captured %v)", u, dst, pageImg.Bounds())
}
