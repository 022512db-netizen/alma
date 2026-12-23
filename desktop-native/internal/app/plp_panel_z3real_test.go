//go:build z3real

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestZ3RealPluginPanel: a plugin's page in a real engine. What it posts
// while it loads and later arrives in order over the plugin channel; what
// the plugin sends before the page is there and after reaches its handler
// in order; a page that names its document, or has a CSP that allows no
// script but its own, still talks; and a new page takes over from the old.
func TestZ3RealPluginPanel(t *testing.T) {
	got := make(chan string, 100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var f struct {
				Type string `json:"type"`
				Data struct {
					ID      string          `json:"id"`
					Message json.RawMessage `json:"message"`
				} `json:"data"`
			}
			if json.Unmarshal(b, &f) == nil && f.Type == "plugin_panel_message" {
				got <- f.Data.ID + " " + string(f.Data.Message)
			}
		}
	}))
	defer srv.Close()

	a := New()
	a.win = z3RealWin
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.ctx = ctx
	open := make(chan struct{}, 1)
	sock := &api.Socket{URL: "ws" + strings.TrimPrefix(srv.URL, "http"), OnConnect: func() { open <- struct{}{} }}
	go sock.Run(ctx)
	select {
	case <-open:
	case <-time.After(10 * time.Second):
		t.Fatal("no socket")
	}
	brPlMu.Lock()
	brPlChannels[a] = &brPlChannel{sock: sock}
	brPlMu.Unlock()
	t.Cleanup(func() { brPlMu.Lock(); delete(brPlChannels, a); brPlMu.Unlock() })

	ui := func(fn func()) {
		done := make(chan struct{})
		z3RealWin.Update(func() { fn(); close(done) })
		<-done
	}
	want := func(what string, msgs ...string) {
		t.Helper()
		for _, m := range msgs {
			select {
			case g := <-got:
				if g != "p:notes "+m {
					t.Fatalf("%s: got %s, want %s", what, g, m)
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("%s: no %s", what, m)
			}
		}
	}
	const page = `<!doctype html><html><head><title>My notes</title>
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-x'">
<script nonce="x">
alma.postMessage('early');
alma.onMessage(m => alma.postMessage({echo: m}));
document.title = 'Renamed over the bell';
</script></head><body><p>one</p></body></html>`
	pn := api.BrPlPanel{ID: "p:notes", Title: "Notes", HTML: page, Instance: "1"}
	send := func(raw string) { a.plpDeliver("p:notes", json.RawMessage(raw)) }
	css := ":root { color-scheme: dark; --alma-background: rgb(1, 2, 3); }"
	var pw *plpWeb
	ui(func() {
		a.plp.css = css
		a.plpUpdate([]api.BrPlPanel{pn})
		send(`1`)
		pw = a.plpWebFor(&pn)
		send(`{"__proto__":2,"s":"</script>\u2028"}`)
	})
	defer ui(func() { a.plpClose() })
	want("loading", `"early"`, `{"echo":1}`)
	select {
	case g := <-got:
		var m struct{ Echo map[string]any }
		if err := json.Unmarshal([]byte(strings.TrimPrefix(g, "p:notes ")), &m); err != nil ||
			m.Echo["__proto__"] != 2.0 || m.Echo["s"] != "</script>\u2028" {
			t.Fatalf("got %s (%v)", g, err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no second message")
	}
	ui(func() {
		for _, m := range []string{"3", "4", "5", "null"} {
			send(m)
		}
	})
	want("later", `{"echo":3}`, `{"echo":4}`, `{"echo":5}`, `{"echo":null}`)

	eval := func(js string) any {
		t.Helper()
		type r struct {
			v   any
			err error
		}
		ch := make(chan r, 1)
		ui(func() {
			pw.w.do(func(v *mygo.WebView) { x, err := v.Page().Eval(js); ch <- r{x, err} })
		})
		x := <-ch
		if x.err != nil {
			t.Fatal(x.err)
		}
		return x.v
	}

	// A fragment, in the theme's colours; the theme changes in place.
	pn.HTML = `<p id="n">two</p><script>let n = 0; alma.onMessage(m => { alma.postMessage(++n + ':' + m) })</script>`
	ui(func() { a.plpUpdate([]api.BrPlPanel{pn}); send(`"a"`); send(`"b"`) })
	want("a new page", `"1:a"`, `"2:b"`)
	if v := eval(`getComputedStyle(document.body).backgroundColor + '|' + getComputedStyle(document.body).paddingTop`); v != "rgb(1, 2, 3)|12px" {
		t.Errorf("fragment's body: %v", v)
	}
	if v := eval(plpThemeJS(strings.Replace(css, "1, 2, 3", "4, 5, 6", 1)) + `; return getComputedStyle(document.body).backgroundColor`); v != "rgb(4, 5, 6)" {
		t.Errorf("theme changed: %v", v)
	}
	ui(func() { send(`"c"`) })
	want("the same page after the theme", `"3:c"`)

	// Many at once, both ways.
	ui(func() {
		for range 50 {
			send(`"x"`)
		}
	})
	for i := 4; i <= 53; i++ {
		want("a burst", fmt.Sprintf(`"%d:x"`, i))
	}

	// The same page for a panel made anew starts over.
	pn.Instance = "2"
	ui(func() { a.plpUpdate([]api.BrPlPanel{pn}); send(`"d"`) })
	want("a panel made anew", `"1:d"`)
}
