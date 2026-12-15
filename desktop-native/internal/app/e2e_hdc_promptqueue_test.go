//go:build e2e

package app

// Background agents asking in turn put up the same "Do you want to proceed?"
// Yes / No permission card one after another ("1 of 4", "2 of 4", ...).
// Every card must accept a GUI click on Yes immediately without keeping the
// previous card's chosen state or waiting for a liveness timeout.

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

func TestE2EHdcPromptQueue(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	fx := hdcLoadFixture(t)
	prefix := "cd ~/dev/wt/magpie-provlink-break && "
	screens := []string{
		testQueuedPermissionScreen("1 of 4", "Rerun red file 1 on main and head", prefix+"rm -rf /tmp/check-1"),
		testQueuedPermissionScreen("2 of 4", "Rerun red file 2 on main and head", prefix+"rm -rf /tmp/check-2"),
		testQueuedPermissionScreen("3 of 4", "Rerun shared cleanup A", prefix+"rm -rf /tmp/check-shared"),
		testQueuedPermissionScreen("4 of 4", "Rerun shared cleanup B", prefix+"rm -rf /tmp/check-shared"),
		"✻ Waiting for 4 background agents to finish\n\n❯ ",
	}
	fx.Screens["p2"] = screens[0]
	for i := range fx.Snapshot.Panes {
		if fx.Snapshot.Panes[i].PaneID == "p2" {
			fx.Snapshot.Panes[i].Status = "blocked"
		}
	}
	inner := hdcFakeHerdr(t, fx)

	var mu sync.Mutex
	stage := 0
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
			_ = json.Unmarshal(body, &req)
			switch req.Method {
			case "pane.read":
				mu.Lock()
				s := screens[stage]
				mu.Unlock()
				w.Header().Set("content-type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"read": map[string]any{"text": s}}})
				return
			case "pane.send_keys":
				mu.Lock()
				sent = append(sent, append([]string(nil), req.Params.Keys...))
				if stage < len(screens)-1 {
					stage++
				}
				mu.Unlock()
				w.Header().Set("content-type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"ok": true}})
				return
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
	tt.SetDark(true)
	t.Cleanup(a.Close)
	e := &hdcE2E{a: a, tt: tt, p: p, cur: "p2"}

	details := []string{
		"Rerun red file 1 on main and head",
		"Rerun red file 2 on main and head",
		"Rerun shared cleanup A",
		"Rerun shared cleanup B",
	}
	for i, detail := range details {
		queue := itoa(i+1) + " of 4"
		e.until(t, "queued prompt "+queue, func() bool {
			return tt.HasText("Do you want to proceed?") && tt.HasText(queue) && tt.HasText(detail) && tt.HasText("Yes")
		})
		// Queue counter and detail must be separate rows, not concatenated onto the title.
		if !tt.HasText("Bash command · from the general-purpose agent") {
			t.Fatalf("step %d: title concatenated with queue/detail; texts=%q", i+1, tt.Texts())
		}
		if i == 0 {
			shot(t, tt, "promptqueue-1")
		}
		mu.Lock()
		before := len(sent)
		mu.Unlock()
		yes := e.find(t, "Yes")
		tt.ClickAt(yes.X+yes.W/2, yes.Y+yes.H/2)
		p.until(t, "Yes click "+queue, 5*time.Second, tt, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(sent) > before
		})
	}

	e.until(t, "queue drained", func() bool {
		return !tt.HasText("Do you want to proceed?")
	})
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("sent %d keys (%v), want 4", len(sent), sent)
	}
	for i, k := range sent {
		if strings.Join(k, ",") != "enter" {
			t.Fatalf("click %d sent %v, want [enter]", i+1, k)
		}
	}
}
