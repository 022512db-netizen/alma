package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The fill report (X: @PZzJMtKm1y73207, 2026-12-01): chat A's agent opened
// a site in the built-in browser, chat B's browser showed another, and
// filling the window with B's dock showed A's page. A's page is parked off
// screen (bp_iab.go) at left 60, top 60, at the dock page's size: beside a
// dock at its own width the two never overlap, filled they do, and the
// parked page, drawn after the dock, was stacked over it. Filled or not,
// the page on screen is B's, over A's parked one.
func TestBrowserFillShowsOwnPageOverParked(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/ui-prefs.json")
	a, _ := liveApp()
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "B", UpdatedAt: time.Now().UTC().Format(time.RFC3339)})
	a.state("t2").data = &api.ThreadWithMessages{Thread: a.threads[1]}
	a.sidebarShown = true

	vA, vB := mygo.NewDetachedWebViewForTest(), mygo.NewDetachedWebViewForTest()
	wa := a.bpWorkspace("ws-a")
	ta := a.bpOpenURL(wa, "https://www.xiaohongshu.com/", "agent")
	ta.view, ta.loaded = vA, ta.url
	wa.agent = ta.id
	wb := a.bpWorkspace("ws-b")
	tb := a.bpOpenURL(wb, "https://www.douyin.com/", "user")
	tb.view, tb.loaded = vB, tb.url

	s := a.artS()
	s.open, s.contentVisible, s.lastCurrent = true, true, "t1"
	s.wsID, s.threadID, s.tab = "ws-a", "t1", artTabPreview
	tt := ui.NewTester(a.View, 1440, 900)
	settle := func() {
		for i := 0; i < 6; i++ {
			tt.Advance(200e6)
			tt.Frame()
		}
	}
	settle()
	// Over to chat B; A's agent page parks.
	a.current, s.lastCurrent = "t2", "t2"
	s.wsID, s.threadID = "ws-b", "t2"
	a.c4AgentTouch("ws-a")
	ta.view = vA // the cap may have let it go before A counted as left

	check := func(state string, x, y float32) {
		t.Helper()
		settle()
		if n := len(a.bpParked()); n != 1 {
			t.Fatalf("%s: %d parked pages, want A's", state, n)
		}
		views, inert := tt.PlacedWebViews()
		ia, ib := -1, -1
		for i, v := range views {
			switch v {
			case ui.NativeWebView(vA):
				ia = i
			case ui.NativeWebView(vB):
				ib = i
			}
		}
		if ia < 0 || ib < 0 {
			t.Fatalf("%s: placed %v, want A's parked page and B's", state, views)
		}
		if !inert[ia] || inert[ib] {
			t.Fatalf("%s: inert A=%v B=%v, want only A", state, inert[ia], inert[ib])
		}
		if ia > ib {
			t.Fatalf("%s: A's parked page stacked over B's page (bottom→top %d, %d)", state, ib, ia)
		}
		if at := tt.WebViewAt(x, y); at != ui.NativeWebView(vB) {
			t.Fatalf("%s: the page at %v,%v is %v, want B's", state, x, y, at)
		}
	}
	check("beside the chat", 1440-150, 450)
	a.artSetFill(true)
	check("filled", 720, 450)
}
