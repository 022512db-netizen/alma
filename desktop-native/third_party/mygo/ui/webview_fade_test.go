package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/surface"
)

type fakeWebView struct{ _ int } // not zero-size: two must have two addresses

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

// A web view faded out is placed under the ones shown, whatever the
// order they are drawn in: the host stacks the native views as placed,
// and the content's hole for the shown one showed the faded one's page
// where the two overlapped (Discord: Melvin, an agent's parked page over
// the browser of the workspace switched to).
func TestFadedOutWebViewPlacedUnderShown(t *testing.T) {
	shown, parked := &fakeWebView{}, &fakeWebView{}
	tt := NewTester(func(c *Context) {
		Box(c.Key("panel")).Absolute().Left(300).Top(0).Size(500, 600).Children(func() {
			WebView(c.Key("panel-wv"), shown).Fill()
		})
		Box(c.Key("park")).Absolute().Left(60).Top(60).Size(500, 400).PassThrough().IgnoreInput(true).Opacity(0).Children(func() {
			WebView(c.Key("park-wv"), parked).Fill()
		})
	}, 800, 600)
	tt.Frame()

	var order []NativeWebView
	for _, v := range tt.h.webViews {
		order = append(order, v.v)
	}
	if len(order) != 2 || order[0] != NativeWebView(parked) || order[1] != NativeWebView(shown) {
		t.Fatalf("placed %v, want the faded-out web view first (under), then the shown one", order)
	}
	if v := tt.WebViewAt(400, 200); v != NativeWebView(shown) {
		t.Fatalf("WebViewAt(400, 200) = %v, want the shown web view", v)
	}
}

// A bar slid over a web view with Translate covers the page where it
// shows, not where its layout box is: Alma's tucked composer tab, slid
// down to the window's edge over the page, took no clicks.
func TestTranslatedBoxCoversWebViewWhereItShows(t *testing.T) {
	page := &fakeWebView{}
	clicks := 0
	tt := NewTester(func(c *Context) {
		Box(c.Key("panel")).Absolute().Left(0).Top(0).Size(800, 600).Children(func() {
			WebView(c.Key("wv"), page).Fill()
		})
		Box(c.Key("tab")).Absolute().Left(350).Top(400).Size(100, 40).Translate(0, 180).OnClick(func() { clicks++ })
	}, 800, 600)
	tt.Frame()

	if v := tt.WebViewAt(400, 590); v != nil {
		t.Fatalf("WebViewAt(400, 590) = %v, want none: the tab shows there", v)
	}
	tt.ClickAt(400, 590)
	if clicks != 1 {
		t.Fatalf("clicks on the translated tab = %d, want 1", clicks)
	}
	if v := tt.WebViewAt(400, 420); v != NativeWebView(page) {
		t.Fatalf("WebViewAt(400, 420) = %v, want the page: the tab no longer shows there", v)
	}
}
