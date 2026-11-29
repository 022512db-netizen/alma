//go:build e2e

package app

// Discord (tangcuyu): typing to an agent on another computer reached over
// the relay, what was being typed was wiped every 3–5 seconds, each time
// the link synced. The computer here is a fake remote Alma behind the
// loopback relay whose herdr streams a new snapshot every second, as a
// host with a working agent does; the composer's text, the input method's
// composition and the focus must all live through it.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// hdmChatFixture is hdsFixture with sessions herdr names by id, so the
// panes open as chats.
func hdmChatFixture(p4 string) map[string]any {
	f := hdsFixture(p4)
	for _, p := range f["panes"].([]any) {
		p.(map[string]any)["agent_session"].(map[string]any)["kind"] = "id"
	}
	return f
}

// hdmBusyHerdr is hdsFakeHerdr whose snapshot keeps changing.
func hdmBusyHerdr(t *testing.T) string {
	t.Helper()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			js(w, map[string]any{"online": true})
		case strings.HasSuffix(r.URL.Path, "/mutes"):
			js(w, map[string]any{"workspaces": []any{}, "tabs": []any{}})
		case strings.HasSuffix(r.URL.Path, "/rpc"):
			js(w, map[string]any{"result": map[string]any{}})
		case strings.HasSuffix(r.URL.Path, "/chat"):
			id := r.URL.Query().Get("pane")
			js(w, map[string]any{"page": map[string]any{"start": 0, "end": 1, "items": []any{map[string]any{
				"id": "i-" + id, "kind": "assistant", "text": "Done.", "images": []any{}, "queued": false,
				"time": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano),
			}}}})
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
		send := func(v any) error {
			b, _ := json.Marshal(v)
			return c.Write(ctx, websocket.MessageText, b)
		}
		_ = send(map[string]any{"type": "herdr", "online": true})
		_ = send(map[string]any{"type": "snapshot", "snapshot": hdmChatFixture("working")})
		go func() {
			for i := 0; ; i++ {
				time.Sleep(time.Second)
				st := "working"
				if i%2 == 0 {
					st = "done"
				}
				if send(map[string]any{"type": "snapshot", "snapshot": hdmChatFixture(st)}) != nil {
					return
				}
			}
		}()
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

func TestE2EHdmRelayDraft(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	local := hdsFakeHerdr(t)
	relay, stop := herdr.RemoteFakeHost(hoE2ECode, hdmBusyHerdr(t))
	defer stop()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(local)
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	if err := tt.Click("Herdr"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "local live", func() bool {
		sel := a.hdsSelected()
		return sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	if err := tt.Click("This Mac"); err != nil {
		t.Fatal(err)
	}
	e.idle(400 * time.Millisecond)
	if err := tt.Click("Add computer…"); err != nil {
		t.Fatal(err)
	}
	e.idle(400 * time.Millisecond)
	a.hds.hdm.addLink, a.hds.hdm.addName = hoE2ELink(relay, hoE2ECode), "Studio"
	e.idle(100 * time.Millisecond)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "added", func() bool { return !a.hds.hdm.adding && len(s.list()) == 1 })
	id := s.list()[0].ID
	// The tunnels are the process's (hdmRemote): leave none dialing this
	// relay once it stops, for the next test pairing the same code.
	t.Cleanup(func() { hdmForget(id) })
	e.wait(t, "remote live", func() bool {
		sel := a.hdsSelected()
		return sel.Host != nil && sel.Host.ID == id && sel.Store != nil && sel.State.Live && len(sel.State.Snapshot.Panes) == 5
	})
	e.idle(800 * time.Millisecond)
	if err := tt.Click("Refactor the hosts list"); err != nil {
		shot(t, tt, "relaydraft-nopane")
		t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
	}
	key := id + ":p3"
	deadline0 := time.Now().Add(15 * time.Second)
	for a.hdcSt().key != key || !tt.HasText("Attach files") && len(tt.FindAll("Attach files")) == 0 {
		if time.Now().After(deadline0) {
			shot(t, tt, "relaydraft-nocomposer")
			t.Fatalf("no composer (hdc key %q, route %q); texts: %s", a.hdcSt().key, a.cvRoute(), strings.Join(tt.Texts(), " | "))
		}
		time.Sleep(50 * time.Millisecond)
		e.idle(50 * time.Millisecond)
	}
	e.idle(800 * time.Millisecond)

	r, ok := tt.Find("Attach files")
	if !ok {
		shot(t, tt, "relaydraft-nocomposer")
		t.Fatalf("no composer; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	tt.ClickAt(r.X+200, r.Y-25)
	e.idle(200 * time.Millisecond)
	tt.Type("hello over the relay ")
	tt.Compose("nihao", 5)
	e.idle(100 * time.Millisecond)
	draft := func() string {
		if d := a.hdcSt().drafts[key]; d != nil {
			return d.text
		}
		return "<none>"
	}
	if got := draft(); got != "hello over the relay " {
		t.Fatalf("draft before the wait %q", got)
	}
	shot(t, tt, "relaydraft-0")

	// 20 s of the link as it runs: heartbeats, network polls, snapshots.
	var problems []string
	deadline := time.Now().Add(20 * time.Second)
	lastSeq := a.hdsSelected().State.Seq
	seqs := 0
	reconnects := []time.Duration{15 * time.Second, 8 * time.Second}
	for time.Now().Before(deadline) {
		// The link starting over, as the heal and the heartbeat do it.
		if len(reconnects) > 0 && time.Until(deadline) < reconnects[0] {
			reconnects = reconnects[1:]
			t.Logf("reconnecting the tunnel")
			a.hds.reg.Reconnect(id)
		}
		time.Sleep(50 * time.Millisecond)
		e.idle(50 * time.Millisecond)
		sel := a.hdsSelected()
		if sel.State.Seq != lastSeq {
			lastSeq = sel.State.Seq
			seqs++
		}
		active, _ := tt.TextInputActive()
		st, _ := hdmRemote().Status(id)
		var msg []string
		if got := draft(); got != "hello over the relay " {
			msg = append(msg, "draft="+got)
		}
		if !active {
			msg = append(msg, "no text input focused")
		}
		if len(msg) > 0 {
			problems = append(problems, time.Until(deadline).Round(100*time.Millisecond).String()+" left: "+
				strings.Join(msg, ", ")+" (tunnel "+string(st.State)+" "+string(st.Route)+")")
			shot(t, tt, "relaydraft-lost")
			break
		}
	}
	t.Logf("snapshots during the wait: %d", seqs)
	if seqs < 5 {
		t.Errorf("only %d snapshots arrived; the remote is not streaming", seqs)
	}
	if len(problems) > 0 {
		t.Fatalf("the composer lost what was typed:\n%s", strings.Join(problems, "\n"))
	}
	// The composition is still the input method's: its Enter commits it
	// into the text, where a lost one would send the message.
	tt.Key(0, ui.KeyEnter)
	e.idle(200 * time.Millisecond)
	if got := draft(); got != "hello over the relay nihao" {
		t.Fatalf("Enter after the wait: draft %q, want the composition committed", got)
	}
}
