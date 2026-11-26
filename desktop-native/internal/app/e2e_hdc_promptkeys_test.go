//go:build e2e

package app

// A long question from the agent (Claude Code's /model, Discord: 菜汤Andy):
// its choices scroll under the wheel within the card instead of running off
// the pane, and ↑/↓ from the empty composer move along them, bring the row
// into view, and Enter answers with it.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

const hdcPromptKeysN = 14

func hdcPromptKeysScreen() string {
	lines := []string{
		"  ✻ Cogitated for 12s",
		"",
		"────────────────────────────────────────────────────────────",
		" Select model",
		"",
	}
	for i := 1; i <= hdcPromptKeysN; i++ {
		cur := "   "
		if i == 1 {
			cur = " ❯ "
		}
		lines = append(lines, cur+itoa(i)+". Model "+itoa(i))
	}
	return strings.Join(append(lines, "", " Enter to confirm · Esc to exit"), "\n")
}

func TestE2EHdcPromptKeys(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	guard := ux1TypingGuard
	ux1TypingGuard = 0
	t.Cleanup(func() { ux1TypingGuard = guard })

	fx := hdcLoadFixture(t)
	fx.Screens["p2"] = hdcPromptKeysScreen()
	for i := range fx.Snapshot.Panes {
		if fx.Snapshot.Panes[i].PaneID == "p2" {
			fx.Snapshot.Panes[i].Status = "blocked"
		}
	}
	inner := hdcFakeHerdr(t, fx)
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
	var sel *hdcSel
	hdcTestSelect = func(a *App) *hdcSel {
		if sel == nil {
			sel = &hdcSel{HostID: "local", HostName: "This Mac", Backend: b, Pane: fx.pane("p2")}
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
	// A short window: fourteen choices are more than half the pane holds.
	tt := ui.NewTester(view, 1280, 600)
	tt.SetScale(2)
	t.Cleanup(a.Close)
	e := &hdcE2E{a: a, tt: tt, p: p, cur: "p2"}
	last := "Model " + itoa(hdcPromptKeysN)
	e.until(t, "the question's choices", func() bool {
		return tt.HasText("Select model") && tt.HasText("Model 1") && tt.HasText(last)
	})
	shot(t, tt, "promptkeys-top")

	composer := ""
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Message ") {
			composer = s
			break
		}
	}
	if composer == "" {
		t.Fatalf("no composer placeholder; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	box := e.find(t, composer)
	first, bottom := e.find(t, "Model 1"), e.find(t, last)
	if bottom.Y+bottom.H <= box.Y {
		t.Fatalf("all %d choices fit above the composer (last row ends at %v, composer at %v): the test wants a list that scrolls",
			hdcPromptKeysN, bottom.Y+bottom.H, box.Y)
	}
	if e.find(t, "Select model").Y < 39 {
		t.Fatal("the question ran off the top of the pane")
	}

	// The wheel scrolls the choices (in either sign the platform uses). A
	// row scrolled out of the card is clipped to nothing, so the last row,
	// coming up, tells.
	x, y := first.X+first.W/2, first.Y+first.H+8
	moved := false
	for _, dy := range []float32{120, -120} {
		tt.Scroll(x, y, 0, dy)
		e.idle(300 * time.Millisecond)
		if r := e.find(t, last); r.Y < bottom.Y-20 {
			moved = true
			break
		}
		e.idle(time.Second) // a new gesture, not the rest of this one
	}
	if !moved {
		t.Fatalf("the wheel left the choices where they were (%s at %v)", last, e.find(t, last).Y)
	}
	shot(t, tt, "promptkeys-wheel")

	// ↑/↓ from the empty composer walk the choices; the last comes into view.
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	e.idle(200 * time.Millisecond)
	var ps *hdcPaneSt
	for _, x := range a.hdcSt().panes {
		if x.sel != nil && x.sel.Pane.ID == "p2" {
			ps = x
		}
	}
	if ps == nil {
		t.Fatal("no chat state for p2")
	}
	for i := 1; i < hdcPromptKeysN; i++ {
		tt.Key(0, ui.KeyDown)
		e.idle(60 * time.Millisecond)
	}
	e.idle(500 * time.Millisecond)
	if got := hdcPromptKbRow(&ps.prompt); got != hdcPromptKeysN-1 {
		t.Fatalf("after %d downs the keyboard is on row %d", hdcPromptKeysN-1, got)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyDown)
	e.idle(500 * time.Millisecond)
	if r := e.find(t, last); r.Y+r.H > box.Y {
		t.Fatalf("%s is on the keyboard but out of view (ends at %v, composer at %v)", last, r.Y+r.H, box.Y)
	}
	shot(t, tt, "promptkeys-bottom")
	if tt.HasText("Down") {
		t.Fatal("arrow keys typed into the composer")
	}

	// Enter answers with the row the arrows moved to.
	mu.Lock()
	n := len(sent)
	mu.Unlock()
	tt.Key(0, ui.KeyEnter)
	var got []string
	p.until(t, "keys for "+last, 10*time.Second, tt, func() bool {
		mu.Lock()
		defer mu.Unlock()
		if len(sent) > n {
			got = sent[n]
			return true
		}
		return false
	})
	want := strings.TrimSuffix(strings.Repeat("down,", hdcPromptKeysN-1), ",") + ",enter"
	if strings.Join(got, ",") != want {
		t.Fatalf("Enter sent %v, want %s", got, want)
	}
}
