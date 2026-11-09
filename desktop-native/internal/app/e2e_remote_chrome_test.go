//go:build e2e

package app

// Remote Browser against a real Chrome: an Alma server whose Chrome Relay
// is connected (ALMA_URL; scripts/e2e-remote-browser.mjs with RB_HOLD_CMD
// sets one up), a link opened there, and the page driven from here.
//
//   RB_HOLD_CMD='cd desktop-native && go test -tags e2e ./internal/app -run TestE2ERemoteBrowserChrome' \
//     node scripts/e2e-remote-browser.mjs

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// rbSite is an internal admin page, the kind only that computer reaches.
func rbSite(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var searched []string
	page := func(title, body string) string {
		return `<!doctype html><title>` + title + `</title><style>
body{margin:0;font:15px -apple-system,system-ui,sans-serif;color:#1f2328;background:#f6f8fa}
header{display:flex;align-items:center;gap:12px;height:56px;padding:0 24px;background:#24292f;color:#fff}
header b{font-size:17px} header span{opacity:.6;font-size:13px;margin-left:auto}
main{padding:24px} form{display:flex;gap:8px;margin-bottom:20px}
input{width:360px;height:36px;padding:0 12px;font-size:15px;border:1px solid #d0d7de;border-radius:6px}
button{height:36px;padding:0 16px;border:0;border-radius:6px;background:#1f883d;color:#fff;font-size:14px}
table{width:100%;border-collapse:collapse;background:#fff;border:1px solid #d0d7de;border-radius:6px}
td,th{padding:10px 14px;border-bottom:1px solid #eaeef2;text-align:left;font-size:14px} th{background:#f6f8fa}
a{color:#0969da;text-decoration:none} .tag{padding:2px 8px;border-radius:10px;background:#ddf4ff;color:#0969da;font-size:12px}
</style><header><b>Acme Admin</b><a style="color:#fff;opacity:.8" href="/">Orders</a><span>signed in as ops@acme.internal</span></header><main>` + body + `</main>`
	}
	rows := func(filter string) string {
		var b strings.Builder
		b.WriteString(`<table><tr><th>Order</th><th>Customer</th><th>Status</th><th>Total</th></tr>`)
		for i := 0; i < 24; i++ {
			status := []string{"paid", "refund requested", "shipped", "pending"}[i%4]
			if filter != "" && !strings.Contains(status, filter) {
				continue
			}
			fmt.Fprintf(&b, `<tr><td><a href="/orders/%d">#%d</a></td><td>Customer %c</td><td><span class="tag">%s</span></td><td>$%d.00</td></tr>`,
				1040+i, 1040+i, 'A'+i%26, status, 20+i*7)
		}
		return b.String() + `</table>`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/html; charset=utf-8")
		switch {
		case r.URL.Path == "/search":
			q := r.URL.Query().Get("q")
			mu.Lock()
			searched = append(searched, q)
			mu.Unlock()
			fmt.Fprint(w, page("Search: "+q, `<form action="/search"><input name="q" value="`+q+`"><button>Search</button></form>`+rows(q)))
		case strings.HasPrefix(r.URL.Path, "/orders/"):
			id := strings.TrimPrefix(r.URL.Path, "/orders/")
			fmt.Fprint(w, page("Order #"+id, `<h2>Order #`+id+`</h2><p>Customer B · refund requested · $27.00</p><p><a href="/">← All orders</a></p>`))
		default:
			fmt.Fprint(w, page("Orders · Acme Admin", `<form action="/search"><input name="q" placeholder="Search orders"><button>Search</button></form>`+rows("")))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), searched...) }
}

func TestE2ERemoteBrowserChrome(t *testing.T) {
	base := os.Getenv("ALMA_URL")
	if base == "" {
		t.Skip("ALMA_URL: an Alma server with the Chrome Relay connected")
	}
	site, searched := rbSite(t)
	host := strings.TrimPrefix(site.URL, "http://")

	b := &herdr.Backend{HostID: "mini", Base: base}
	pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", Remote: true, Backend: b}
	a, p, tt := hdtE2E(t, 1100, 800, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtRemoteScreen(c, pal, pane, func() {}) })
	})
	t.Cleanup(func() {
		if t.Failed() {
			s := a.hdt()
			t.Logf("remoteTab=%v remoteWin=%v opening=%v browsers=%d texts=%q", s.remoteTab, s.remoteWin, s.remoteOpening, len(s.browsers), tt.Texts())
			if st := s.browsers["mini"]; st != nil {
				ls := st.live.State()
				ls.Still = nil
				t.Logf("live=%+v img=%v searched=%v", ls, st.img != nil, searched())
			}
			shot(t, tt, "rb-fail")
		}
	})
	state := func() herdr.BrowserLiveState {
		if st := a.hdt().browsers["mini"]; st != nil {
			return st.live.State()
		}
		return herdr.BrowserLiveState{}
	}
	// The pump runs posted work without asking for a frame (a window's
	// Update does): render after it.
	settle := func(d time.Duration) { hdtSettle(p, tt, d); tt.Frame() }
	pictured := func() bool { st := a.hdt().browsers["mini"]; return st != nil && st.img != nil }
	waitTitle := func(what, title string) {
		t.Helper()
		p.until(t, what, 20*time.Second, tt, func() bool { return state().Title == title && pictured() })
		settle(700 * time.Millisecond) // the frames after the load
	}
	// page maps a point of the page (CSS px) to the window.
	page := func(x, y float64) (float32, float32) {
		t.Helper()
		r, ok := tt.Find(host)
		ls := state()
		if !ok || ls.Width <= 0 {
			t.Fatalf("no page surface (%q): %+v", host, ls.Width)
		}
		return r.X + float32(x)*r.W/float32(ls.Width), r.Y + float32(y)*r.H/float32(ls.Height)
	}

	a.hdtStartRemoteOpen("mini", "Studio Mac", b, site.URL+"/", nil)
	waitTitle("the page", "Orders · Acme Admin")
	if a.hdt().remoteTab["mini"] <= 0 {
		t.Fatalf("not a Chrome tab: %+v", a.hdt().remoteTab)
	}
	if !tt.HasText("Orders · Acme Admin") || !tt.HasText("Studio Mac") {
		t.Fatalf("header: %q", tt.Texts())
	}
	shot(t, tt, "rb-1-page")

	// Click the search field over there, type, Enter.
	tt.ClickAt(page(200, 98))
	settle(300 * time.Millisecond)
	tt.Type("refund")
	tt.Key(0, ui.KeyEnter)
	waitTitle("the search", "Search: refund")
	if got := searched(); len(got) == 0 || got[len(got)-1] != "refund" {
		t.Fatalf("searched %v", got)
	}
	shot(t, tt, "rb-2-search")

	// ⌘A, then type over it: a chord, not an "a".
	tt.ClickAt(page(200, 98))
	settle(200 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("paid")
	tt.Key(0, ui.KeyEnter)
	waitTitle("⌘A replaced the query", "Search: paid")

	// The wheel scrolls the page there.
	seq := state().StillSeq
	x, y := page(500, 400)
	for i := 0; i < 6; i++ {
		tt.Wheel(x, y, 0, -60)
		settle(60 * time.Millisecond)
	}
	p.until(t, "a scrolled frame", 10*time.Second, tt, func() bool { return state().StillSeq > seq })
	settle(500 * time.Millisecond)
	shot(t, tt, "rb-3-scrolled")

	// The address bar.
	// The field holds the address (a value, not text the tester lists):
	// click it, just right of Refresh.
	r, ok := tt.Find("Refresh")
	if !ok {
		t.Fatalf("no toolbar: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W+200, r.Y+r.H/2)
	settle(200 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(site.URL + "/orders/1041")
	tt.Key(0, ui.KeyEnter)
	waitTitle("the address", "Order #1041")
	shot(t, tt, "rb-4-address")

	// Back.
	if err := tt.Click("Go back"); err != nil {
		t.Fatal(err)
	}
	waitTitle("back", "Search: paid")

	// A second link from the conversation: a second tab, the strip shows.
	a.hdtStartRemoteOpen("mini", "Studio Mac", b, site.URL+"/orders/1043", nil)
	p.until(t, "two tabs", 20*time.Second, tt, func() bool { return len(state().Tabs) == 2 })
	waitTitle("the second tab", "Order #1043")
	if !tt.HasText("Search: paid") {
		t.Fatalf("strip: %q", tt.Texts())
	}
	shot(t, tt, "rb-5-tabs")
	if err := tt.Click("Search: paid"); err != nil {
		t.Fatal(err)
	}
	waitTitle("the first tab again", "Search: paid")

	tt.SetDark(true)
	settle(300 * time.Millisecond)
	shot(t, tt, "rb-6-dark")

	// Out to the whole screen.
	if err := tt.Click("Show the whole screen"); err != nil {
		t.Fatal(err)
	}
	settle(300 * time.Millisecond)
	if a.hdt().remoteTab["mini"] != 0 {
		t.Fatal("still the browser")
	}
}
