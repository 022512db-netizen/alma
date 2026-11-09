package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

type fakeWebView struct{}

func (*fakeWebView) SurfaceWebView(*surface.Conn) platform.WebView { return nil }

// A web view kept painting under a box faded to nothing, as Alma parks an
// agent's page off screen, is still placed (WebKit keeps painting it) but
// takes no pointer: the content under it does (alma-releases#220).
func TestFadedOutWebViewTakesNoPointer(t *testing.T) {
	parked, shown := &fakeWebView{}, &fakeWebView{}
	clicks := 0
	opacity := float32(0)
	tt := NewTester(func(c *Context) {
		Column(c.Key("root")).Fill().Children(func() {
			Box(c.Key("sidebar")).Size(400, 600).OnClick(func() { clicks++ })
		})
		Box(c.Key("park")).Absolute().Left(60).Top(60).Size(300, 200).PassThrough().Opacity(opacity).Children(func() {
			WebView(c.Key("park-wv"), parked).Fill()
		})
		Box(c.Key("panel")).Absolute().Left(500).Top(0).Size(200, 200).Children(func() {
			WebView(c.Key("panel-wv"), shown).Fill()
		})
	}, 800, 600)
	tt.Frame()

	var placed bool
	for _, v := range tt.h.webViews {
		if v.v == NativeWebView(parked) {
			placed = true
		}
	}
	if !placed {
		t.Fatal("the faded-out web view is not placed: its page would stop painting")
	}
	if v := tt.WebViewAt(100, 100); v != nil {
		t.Fatalf("WebViewAt(100, 100) = %v, want none: a faded-out web view takes the pointer", v)
	}
	tt.ClickAt(100, 100)
	if clicks != 1 {
		t.Fatalf("clicks under the faded-out web view = %d, want 1", clicks)
	}
	if v := tt.WebViewAt(600, 100); v != NativeWebView(shown) {
		t.Fatalf("WebViewAt(600, 100) = %v, want the shown web view", v)
	}

	// Faded in, it takes the pointer again.
	opacity = 1
	tt.Frame()
	if v := tt.WebViewAt(100, 100); v != NativeWebView(parked) {
		t.Fatalf("WebViewAt(100, 100) at opacity 1 = %v, want the web view", v)
	}
}
