//go:build e2e

package app

// fa4: the herdr screen's clipboard and input method against origin's
// TerminalText in Chromium (z6-out/copy): a drag over blank rows copies one
// line break per run of them with trailing spaces kept, a triple click takes
// the line break, a paste of lines goes up bracketed, and an input method's
// composition shows over the screen until it commits as typed text.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa4Host is hdtFakeHost behind a proxy that keeps the text each
// pane.send_text sends.
func fa4Host(t *testing.T, f *hdtFixtures) (*httptest.Server, func() []string) {
	inner := hdtFakeHost(t, f)
	u, _ := url.Parse(inner.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/herdr/rpc" {
			raw, _ := io.ReadAll(r.Body)
			var body struct {
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.Unmarshal(raw, &body)
			if body.Method == "pane.send_text" {
				s, _ := body.Params["text"].(string)
				mu.Lock()
				sent = append(sent, s)
				mu.Unlock()
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), sent...)
	}
}

func TestE2EFa4HdtClipboard(t *testing.T) {
	f := hdtLoadFixtures(t)
	f.Screen += "\r\nfa4abc  \r\n\r\nfa4def\r\n\r\nfa4ghi"
	srv, sent := fa4Host(t, f)
	pane := &hdtPane{HostID: herdr.LocalHostID, HostName: "This Mac", ID: "p1", AgentStatus: "idle", Backend: &herdr.Backend{HostID: herdr.LocalHostID, Base: srv.URL}}
	a, p, tt := hdtE2E(t, 1014, 742, func(a *App, c *ui.Context, pal *theme.Palette) {
		ui.Column(c).Grow(1).FillHeight().Children(func() { a.hdtScreen(c, pal, pane) })
	})
	key := pane.HostID + "|" + pane.ID
	row := func(st *hdtScreenState, sub string) int {
		for r, rw := range st.rows {
			if strings.HasPrefix(string(rw.text), sub) {
				return r
			}
		}
		t.Fatalf("no row %q", sub)
		return -1
	}
	// at is the middle of rune k of row r, in the window.
	at := func(st *hdtScreenState, r, k int) (float32, float32) {
		rw := st.rows[r]
		x := hdtPadX - st.scrollX + (rw.xs[k]+rw.xs[k+1])/2
		y := hdtPadTop - st.scrollY + (float32(r)+0.5)*st.metrics.lh
		return x, y
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		p.until(t, "the screen", 10*time.Second, tt, func() bool {
			st := a.hdt().screens[key]
			return st != nil && strings.Contains(st.feed.State().Text, "fa4ghi")
		})
		tt.Move(2, 2)
		hdtSettle(p, tt, 500*time.Millisecond)
		st := a.hdt().screens[key]
		ra, rd, rg := row(st, "fa4abc"), row(st, "fa4def"), row(st, "fa4ghi")
		if rd != ra+2 || rg != rd+2 {
			t.Fatalf("%s: rows %d %d %d, want blank rows between", scheme, ra, rd, rg)
		}

		// A drag from the b of abc to the e of def, over the blank row:
		// Chromium copies "bc  \nde" (z6-out/copy case A, F).
		edge := func(r, k int) (float32, float32) {
			x, y := at(st, r, 0)
			return x - (st.rows[r].xs[0]+st.rows[r].xs[1])/2 + st.rows[r].xs[k] + 0.3, y
		}
		x0, y0 := edge(ra, 4)
		x1, y1 := edge(rd, 5)
		tt.Press(x0, y0)
		for i := 1; i <= 8; i++ {
			tt.Move(x0+(x1-x0)*float32(i)/8, y0+(y1-y0)*float32(i)/8)
			hdtSettle(p, tt, 20*time.Millisecond)
		}
		tt.Release(x1, y1)
		hdtSettle(p, tt, 200*time.Millisecond)
		want := string(st.rows[ra].text[4:]) + "\nfa4de" // "bc  " if herdr keeps the spaces
		if got := st.selText(); got != want {
			t.Errorf("%s: drag over a blank row took %q, want %q", scheme, got, want)
		}
		tt.SetClipboard("")
		tt.Command("copy")
		hdtSettle(p, tt, 100*time.Millisecond)
		if got := tt.Clipboard(); got != want {
			t.Errorf("%s: copy wrote %q, want %q", scheme, got, want)
		}
		shot(t, tt, "fa4-hdt-blank-sel-"+scheme)

		// A triple click on a blank row takes its line break (case t3),
		// on a row before others the row and its break (t1).
		hdtSettle(p, tt, 800*time.Millisecond)
		bx, by := at(st, ra, 0)
		by += st.metrics.lh
		for i := 0; i < 3; i++ {
			tt.ClickAt(bx, by)
		}
		hdtSettle(p, tt, 200*time.Millisecond)
		if got := st.selText(); got != "\n" {
			t.Errorf("%s: triple click on a blank row took %q, want %q", scheme, got, "\n")
		}
		hdtSettle(p, tt, 800*time.Millisecond)
		ax, ay := at(st, ra, 1)
		for i := 0; i < 3; i++ {
			tt.ClickAt(ax, ay)
		}
		hdtSettle(p, tt, 200*time.Millisecond)
		if got, w := st.selText(), string(st.rows[ra].text)+"\n"; got != w {
			t.Errorf("%s: triple click took %q, want %q", scheme, got, w)
		}
		shot(t, tt, "fa4-hdt-line-sel-"+scheme)

		// Paste: lines go up as one bracketed paste with \r breaks.
		n := len(sent())
		tt.SetClipboard("one\ntwo")
		tt.Command("paste")
		p.until(t, "the paste", 5*time.Second, tt, func() bool { return len(sent()) > n })
		if got := sent()[n]; got != "\x1b[200~one\rtwo\x1b[201~" {
			t.Errorf("%s: paste sent %q", scheme, got)
		}

		// An input method's composition shows, then commits as text.
		tt.Compose("にほ", 2)
		hdtSettle(p, tt, 150*time.Millisecond)
		if st.composing != "にほ" || !tt.HasText("にほ") {
			t.Errorf("%s: composing %q, shown %v", scheme, st.composing, tt.HasText("にほ"))
		}
		shot(t, tt, "fa4-hdt-ime-"+scheme)
		n = len(sent())
		tt.Type("日本")
		p.until(t, "the commit", 5*time.Second, tt, func() bool { return len(sent()) > n })
		if got := sent()[n]; got != "日本" || st.composing != "" {
			t.Errorf("%s: commit sent %q, composing %q", scheme, got, st.composing)
		}
		tt.Key(0, ui.KeyEscape)
		st.sel = hdtSel{}
		hdtSettle(p, tt, 300*time.Millisecond)
	}
}
