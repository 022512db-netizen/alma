//go:build e2e

package app

// The herdr sidebar with Herdr Core not installed: it offers to install
// it, says so while the host's Alma installs and starts it, and shows the
// agents once herdr answers.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// hdsSetupFake is a host whose herdr is offline until /api/herdr/setup/install.
type hdsSetupFake struct {
	mu        sync.Mutex
	phase     string // missing, installing, online
	installed chan struct{}
	conns     []func(any)
}

func (f *hdsSetupFake) message() []any {
	if f.phase == "online" {
		return []any{map[string]any{"type": "herdr", "online": true}, map[string]any{"type": "snapshot", "snapshot": hdsFixture("idle")}}
	}
	return []any{map[string]any{"type": "herdr", "online": false, "reason": "No herdr socket", "setup": map[string]any{"phase": f.phase}}}
}

func (f *hdsSetupFake) set(phase string) {
	f.mu.Lock()
	f.phase = phase
	msgs, conns := f.message(), append([]func(any){}, f.conns...)
	f.mu.Unlock()
	for _, send := range conns {
		for _, m := range msgs {
			send(m)
		}
	}
}

func (f *hdsSetupFake) serve(t *testing.T) string {
	t.Helper()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			f.mu.Lock()
			on := f.phase == "online"
			f.mu.Unlock()
			js(w, map[string]any{"online": on})
		case strings.HasSuffix(r.URL.Path, "/setup/install"):
			close(f.installed)
			f.set("installing")
			// Released by the test once it has seen "installing".
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/mutes"):
			js(w, map[string]any{"workspaces": []any{}, "tabs": []any{}})
		default:
			js(w, map[string]any{})
		}
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		var wmu sync.Mutex
		send := func(v any) {
			b, _ := json.Marshal(v)
			wmu.Lock()
			defer wmu.Unlock()
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		f.mu.Lock()
		f.conns = append(f.conns, send)
		msgs := f.message()
		f.mu.Unlock()
		for _, m := range msgs {
			send(m)
		}
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String()
}

func TestE2EHdsSetupLight(t *testing.T) { hdsSetupE2E(t, false) }
func TestE2EHdsSetupDark(t *testing.T)  { hdsSetupE2E(t, true) }

func hdsSetupE2E(t *testing.T, dark bool) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	f := &hdsSetupFake{phase: "missing", installed: make(chan struct{})}
	fake := f.serve(t)

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	tt.SetDark(dark)
	a.hdsConnect(fake)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	e.wait(t, "setup state", func() bool { return a.hdsSelected().State.Setup.Phase == "missing" })
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	away := func() { tt.Move(900, 780) }
	away()
	e.idle(800 * time.Millisecond)
	if !tt.HasText("Herdr Core isn't installed") || !tt.HasText("Install Herdr Core") {
		t.Fatalf("no install offer; texts %q", tt.Texts())
	}
	shot(t, tt, scheme+"-setup-1-missing")

	if err := tt.Click("Install Herdr Core"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.installed:
	case <-time.After(5 * time.Second):
		t.Fatal("the button didn't ask the host to install")
	}
	e.wait(t, "installing", func() bool { tt.Frame(); return tt.HasText("Installing Herdr Core…") })
	away()
	e.idle(300 * time.Millisecond)
	shot(t, tt, scheme+"-setup-2-installing")

	f.set("online")
	e.wait(t, "agents", func() bool { tt.Frame(); return tt.HasText("Refactor the hosts list") })
	away()
	e.idle(800 * time.Millisecond)
	shot(t, tt, scheme+"-setup-3-online")
}
