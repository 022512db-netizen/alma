//go:build e2e

package app

// The tool row's model and effort chips are the new chat's pickers
// (hds_picker.go): a pick sends Claude Code's own /model <id> and
// /effort <level>, and the context count beside Send sends /compact
// (Discord: -。-).

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestE2EHdcQuickCommands(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fx := hdcLoadFixture(t)
	inner := hdcFakeHerdr(t, fx)
	var mu sync.Mutex
	var prompts []string
	u, _ := url.Parse(inner.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/herdr/rpc" {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			var req struct {
				Method string `json:"method"`
				Params struct {
					Text string `json:"text"`
				} `json:"params"`
			}
			json.Unmarshal(body, &req)
			if req.Method == "agent.prompt" {
				mu.Lock()
				prompts = append(prompts, req.Params.Text)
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
	tt := ui.NewTester(view, 1280, 820)
	tt.SetScale(2)
	t.Cleanup(a.Close)
	e := &hdcE2E{a: a, tt: tt, p: p, cur: "p2"}
	model := herdr.ModelDisplayName("claude-opus-5-5")
	e.until(t, "the tool row's model", func() bool { return tt.HasText(model) })
	if dir := os.Getenv("HDC_QUICK_SHOTS"); dir != "" {
		f, _ := os.Create(filepath.Join(dir, "toolrow.png"))
		_ = png.Encode(f, tt.Image())
		f.Close()
	}
	press := func(label, want string) {
		t.Helper()
		mu.Lock()
		n := len(prompts)
		mu.Unlock()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		e.p.until(t, want, 10*time.Second, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(prompts) > n && prompts[n] == want
		})
		e.idle(300 * time.Millisecond)
	}
	open := func(chip, shotName string) {
		t.Helper()
		if err := tt.Click(chip); err != nil {
			t.Fatalf("%s: %v; texts: %v", chip, err, tt.Texts())
		}
		e.idle(300 * time.Millisecond)
		if dir := os.Getenv("HDC_QUICK_SHOTS"); dir != "" {
			f, _ := os.Create(filepath.Join(dir, shotName+".png"))
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	// The host here lists no models: Claude Code's own aliases, the one
	// the transcript's model is of checked.
	open(model, "models")
	if !tt.HasText("Sonnet") || !tt.HasText("Haiku") {
		t.Fatalf("no model list; texts: %v", tt.Texts())
	}
	press("Sonnet", "/model sonnet")
	open("Medium", "efforts")
	press("High", "/effort high")
	press("Compact context", "/compact")
}
