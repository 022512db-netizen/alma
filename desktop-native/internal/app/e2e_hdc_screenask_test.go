//go:build e2e

package app

// A question the agent doesn't report itself blocked on (Claude Code's
// "Teach auto mode" dialog, Discord: melvin0713_nnm): the chat finds it on
// the screen, shows it with its fields, and answers with the keys the
// dialog takes.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const hdcTeachScreen = "  要接 #611 的话我现在就开始 ff 分支。\n\n✻ Cogitated for 5m 24s · done 20:01\n" +
	"────────────────────────────────────────────────────────────\n  ───────────────\n" +
	"  Teach auto mode about your environment?\n\n" +
	"  Claude Code reads this project, your recent Claude sessions, and optionally your shell history and other\n" +
	"  repositories. Claude analyzes this data and customizes auto mode to make better decisions.\n\n" +
	"  ❯ How you use Claude here     ‹ Mixed ›\n" +
	"    Also scan shell history     true\n" +
	"    Also scan your other repos  false\n\n" +
	"    Continue\n\n" +
	"  ←/→ to change · Enter to continue · Esc to cancel\n"

func testE2EHdcScreenAsk(t *testing.T, dark bool) {
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fx := hdcLoadFixture(t)
	fx.Screens["p2"] = hdcTeachScreen
	inner := hdcFakeHerdr(t, fx)
	// The keys the chat sends, on their way to the fake host.
	var mu sync.Mutex
	var sent [][]string
	u, _ := url.Parse(inner.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/herdr/rpc" {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			var req struct {
				Method string `json:"method"`
				Params struct {
					Keys []string `json:"keys"`
				} `json:"params"`
			}
			json.Unmarshal(body, &req)
			if req.Method == "pane.send_keys" {
				mu.Lock()
				sent = append(sent, req.Params.Keys)
				mu.Unlock()
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	b := herdr.NewChatBackend("local", front.URL)
	e := &hdcE2E{cur: "p2"}
	var sel *hdcSel
	hdcTestSelect = func(a *App) *hdcSel {
		if sel == nil {
			cp := fx.pane("p2")
			if cp.AgentStatus == "blocked" || cp.AgentStatus == "working" {
				t.Fatalf("p2 is %s; the test wants an idle pane", cp.AgentStatus)
			}
			sel = &hdcSel{HostID: "local", HostName: "This Mac", Backend: b, Pane: cp}
		}
		return sel
	}
	t.Cleanup(func() { hdcTestSelect = nil })
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	view := func(c *ui.Context) {
		pl := a.palette(c)
		cgDocRoot(ui.Box(c).Fill().Background(pl.Background)).Children(func() {
			ui.Column(c.Key("hdc-e2e-main")).Fill().Padding(39, 0, 0, 266).Children(func() {
				a.hdcPane(c, pl)
			})
		})
	}
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	tt.SetDark(dark)
	t.Cleanup(a.Close)
	e.a, e.tt, e.p = a, tt, p

	e.until(t, "the dialog in the chat", func() bool {
		return tt.HasText("Teach auto mode about your environment?") && tt.HasText("Mixed") && tt.HasText("Continue")
	})
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "screenask-"+scheme)
	if os.Getenv("ALMA_E2E_SHOTS") == "" {
		t.Log("texts:", strings.Join(tt.Texts(), " | "))
	}

	click := func(s string) []string {
		t.Helper()
		mu.Lock()
		n := len(sent)
		mu.Unlock()
		r := e.find(t, s)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		var got []string
		e.p.until(t, "keys for "+s, 10*time.Second, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			if len(sent) > n {
				got = sent[n]
				return true
			}
			return false
		})
		e.idle(600 * time.Millisecond)
		return got
	}
	if got := click("Also scan shell history"); strings.Join(got, ",") != "down,right" {
		t.Fatalf("a field: sent %v, want down,right", got)
	}
	if got := click("Continue"); strings.Join(got, ",") != "down,down,down,enter" {
		t.Fatalf("Continue: sent %v, want down,down,down,enter", got)
	}
}

func TestE2EHdcScreenAskLight(t *testing.T) { testE2EHdcScreenAsk(t, false) }
func TestE2EHdcScreenAskDark(t *testing.T)  { testE2EHdcScreenAsk(t, true) }
