//go:build e2e

package app

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// x3WideFake is a WebKit-shaped page 250x120 CSS pixels in a 100x50 view
// (@2x): each capture is painted with the tile it shows, so the stitch is
// told apart.
type x3WideFake struct {
	*brIabNativeFake
	mu     sync.Mutex
	sx, sy float64
}

func (f *x3WideFake) Eval(js string) (any, error) {
	switch {
	case js == x3ShotMeasureJS:
		f.brIabFake.Eval(js)
		f.mu.Lock()
		defer f.mu.Unlock()
		return []any{100.0, 50.0, 100.0, 50.0, 250.0, 120.0, f.sx, f.sy}, nil
	case strings.Contains(js, "window.scrollTo(") && strings.Contains(js, "return [scrollX, scrollY]"):
		f.brIabFake.Eval(js)
		var x, y float64
		fmt.Sscanf(js[strings.Index(js, "window.scrollTo(")+len("window.scrollTo("):], "%g, %g", &x, &y)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.sx, f.sy = min(x, 150), min(y, 70)
		return []any{f.sx, f.sy}, nil
	}
	return f.brIabNativeFake.Eval(js)
}

// x3TileColor is the color of the capture scrolled to (sx, sy).
func x3TileColor(sx, sy float64) color.RGBA {
	return color.RGBA{uint8(sx), uint8(sy), 200, 255}
}

func (f *x3WideFake) Capture() ([]byte, error) {
	f.mu.Lock()
	c := x3TileColor(f.sx, f.sy)
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for i := 0; i < 200*100; i++ {
		img.Set(i%200, i/200, c)
	}
	img.Set(0, 0, color.RGBA{1, 2, 3, 255})
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

// TestE2EX3Iab: `dialog stop` leaves the open dialog to a later accept
// (origin's dialogStop never answers it); WebKit's fullPage covers a page
// wider than the view; a WebView2-shaped page gets CUA input through CDP's
// Input domain, as origin's cuaMouse/cuaType/cuaKeypress.
func TestE2EX3Iab(t *testing.T) {
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	var fk *x3WideFake
	a.brIab().newFake = func(tab *bpTab) brIabPage {
		fk = &x3WideFake{brIabNativeFake: &brIabNativeFake{brIabFake: &brIabFake{}}}
		return fk
	}
	tt := ui.NewTester(a.View, 1280, 800)
	defer a.Close()
	if code, out := brIabDirect(t, a, p, tt, "navigate", map[string]any{"url": "https://example.test/x3"}); code != 200 {
		t.Fatalf("navigate: %d %v", code, out)
	}

	// Dialogs: a confirm opens while watched; stop doesn't answer it.
	brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "watch"})
	answers := make(chan [2]any, 4)
	answer := func(accept bool, text string) { answers <- [2]any{accept, text} }
	if !fk.open(mygo.NewScriptDialog("confirm", "Leave?", "", "https://example.test/x3", answer)) {
		t.Fatal("watching host did not take the dialog")
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "stop"}); out["success"] != true {
		t.Fatalf("dialog stop: %v", out)
	}
	select {
	case got := <-answers:
		t.Fatalf("stop answered the open dialog: %v", got)
	default:
	}
	if fk.open(mygo.NewScriptDialog("alert", "later", "", "", func(bool, string) {})) {
		t.Fatal("host took a new dialog after stop")
	}
	// accept (which watches again in origin) answers the dialog still open.
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "accept"}); out["success"] != true {
		t.Fatalf("accept after stop: %v", out)
	}
	select {
	case got := <-answers:
		if got[0] != true {
			t.Fatalf("answered %v", got)
		}
	default:
		t.Fatal("the dialog left open by stop was not answered")
	}
	if _, out := brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "dismiss"}); out["success"] != false {
		t.Fatalf("dismiss with nothing open: %v", out)
	}
	brIabDirect(t, a, p, tt, "dialog", map[string]any{"action": "stop"})

	// fullPage of a 250x120 page in a 100x50 view: 3x3 tiles, stitched.
	code, out := brIabDirect(t, a, p, tt, "screenshot", map[string]any{"fullPage": true})
	if code != 200 || out["width"] != 250.0 || out["height"] != 120.0 {
		t.Fatalf("wide fullPage: %d %v", code, out)
	}
	raw, _ := base64.StdEncoding.DecodeString(out["image_base64"].(string))
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ x, y, sx, sy float64 }{
		{50, 25, 0, 0}, {150, 25, 100, 0}, {240, 25, 150, 0}, // the last column scrolls to the end
		{50, 75, 0, 50}, {240, 115, 150, 70},
	} {
		want := x3TileColor(c.sx, c.sy)
		if got := color.RGBAModel.Convert(img.At(int(c.x), int(c.y))).(color.RGBA); got != want {
			t.Errorf("at %v,%v: %v, want the tile at %v,%v (%v)", c.x, c.y, got, c.sx, c.sy, want)
		}
	}
	if !fk.saw("data-alma-iab-hid") {
		t.Error("fixed elements were not hidden after the first tile")
	}

	// WebView2: trusted input over CDP.
	fk.brIabNativeFake.mu.Lock()
	fk.cdp, fk.sent = true, nil
	fk.brIabNativeFake.mu.Unlock()
	brIabDirect(t, a, p, tt, "cua", map[string]any{"action": "double_click", "x": 10, "y": 20})
	brIabDirect(t, a, p, tt, "cua", map[string]any{"action": "type", "text": "hé"})
	brIabDirect(t, a, p, tt, "cua", map[string]any{"action": "keypress", "keys": []any{"enter"}})
	brIabDirect(t, a, p, tt, "cua", map[string]any{"action": "keypress", "keys": "ctrl+a"})
	brIabDirect(t, a, p, tt, "cua", map[string]any{"action": "scroll", "x": 1, "y": 2, "deltaY": 300})
	fk.brIabNativeFake.mu.Lock()
	sent := strings.Join(fk.sent, "\n")
	fk.brIabNativeFake.mu.Unlock()
	for _, want := range []string{
		`Input.dispatchMouseEvent {"type":"mouseMoved","x":10,"y":20}`,
		`Input.dispatchMouseEvent {"button":"left","clickCount":1,"type":"mousePressed","x":10,"y":20}`,
		`Input.dispatchMouseEvent {"button":"left","clickCount":2,"type":"mouseReleased","x":10,"y":20}`,
		`Input.insertText {"text":"hé"}`,
		`Input.dispatchKeyEvent {"code":"Enter","key":"Enter","modifiers":0,"nativeVirtualKeyCode":13,"text":"\r","type":"keyDown","windowsVirtualKeyCode":13}`,
		`Input.dispatchKeyEvent {"code":"Enter","key":"Enter","modifiers":0,"nativeVirtualKeyCode":13,"type":"keyUp","windowsVirtualKeyCode":13}`,
		`Input.dispatchKeyEvent {"code":"KeyA","key":"a","modifiers":2,"nativeVirtualKeyCode":65,"text":"a","type":"rawKeyDown","windowsVirtualKeyCode":65}`,
		`Input.dispatchMouseEvent {"deltaX":0,"deltaY":300,"type":"mouseWheel","x":1,"y":2}`,
	} {
		if !strings.Contains(sent, want) {
			t.Errorf("not sent: %s\nsent:\n%s", want, sent)
		}
	}
	if fk.saw("new PointerEvent('pointerdown'") {
		t.Error("CUA was synthesized in the page with CDP at hand")
	}
}
