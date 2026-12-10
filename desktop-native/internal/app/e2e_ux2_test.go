//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EUx2: a message queued behind a running turn goes out when the
// turn ends even while another thread is open, and a thread's unsent text
// is still in its composer after a restart.
func TestE2EUx2(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	uxDraftPersist = true // the unit tests' init turns it off
	defer func() { uxDraftPersist = false }()
	llm := slowLLMN(t, 10)
	put := func(method, path string, body any) {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	// What this test sets is undone when it ends: a later test that wants no
	// default model must not get one pointing at this mock's closed port.
	prevModel := ""
	if resp, err := http.Get(base + "/api/settings"); err == nil {
		var cur struct {
			Chat struct {
				DefaultModel string `json:"defaultModel"`
			} `json:"chat"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&cur)
		resp.Body.Close()
		prevModel = cur.Chat.DefaultModel
	}
	t.Cleanup(func() {
		put("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": prevModel}})
		put("DELETE", "/api/providers/slow", nil)
	})
	put("POST", "/api/providers", map[string]any{"id": "slow", "name": "Slow", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"slow-1"}, "apiFormat": "openai-chat"})
	put("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "slow:slow-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	start := func() (*App, *pump, *ui.Tester) {
		p := &pump{ch: make(chan func(), 4096)}
		a := New()
		a.post = p.post
		tt := ui.NewTester(a.View, 1280, 820)
		tt.SetScale(2)
		a.Connect(base)
		p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady && len(a.models) > 0 })
		return a, p, tt
	}
	userTexts := func(a *App, id string) []string {
		var out []string
		if ts := a.states[id]; ts != nil && ts.data != nil {
			for i := range ts.data.Messages {
				if m := &ts.data.Messages[i]; m.Role() == "user" {
					out = append(out, strings.TrimSpace(messageText(m)))
				}
			}
		}
		return out
	}

	a, p, tt := start()
	a.send("first")
	p.until(t, "streaming", 30*time.Second, tt, func() bool { return a.current != "" && a.generating[a.current] })
	id := a.current
	if a.sb.revealed != id { // the first send keeps the sidebar's scroll (T3Code #37557)
		t.Fatalf("the first send asked the sidebar to reveal the new chat: revealed %q", a.sb.revealed)
	}
	a.cmpEnqueue(id, "and then this", nil)
	a.navigate("") // away to a new chat while the turn runs
	p.until(t, "queued sent in the background", 40*time.Second, tt, func() bool {
		u := userTexts(a, id)
		return len(u) == 2 && u[1] == "and then this"
	})
	if a.current != "" {
		t.Fatalf("the flush opened the thread: current %q", a.current)
	}
	p.until(t, "second turn done", 40*time.Second, tt, func() bool { return !a.generating[id] })

	// An unsent thought in the thread, then a restart.
	a.navigate(id)
	p.until(t, "thread open", 10*time.Second, tt, func() bool { return a.current == id })
	tt.Frame()
	shot(t, tt, "ux2-before-type")
	tt.Type("half a thought")
	tt.Frame()
	if a.draft[id] != "half a thought" {
		t.Fatalf("typed %q", a.draft[id])
	}
	for end := time.Now().Add(time.Second); time.Now().Before(end); { // past the 300ms write
		tt.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	a.Close()
	artPrefsMu.Lock()
	artPrefsData = nil // a new process reads the file
	artPrefsMu.Unlock()

	a2, p2, tt2 := start()
	defer a2.Close()
	a2.navigate(id)
	p2.until(t, "draft back", 10*time.Second, tt2, func() bool { return a2.current == id && a2.draft[id] == "half a thought" })
	tt2.Frame()
	shot(t, tt2, "ux2-draft-restored")
}

// TestE2EUx3: holding ⌘ numbers the sidebar's threads; ⌘2 opens the second.
func TestE2EUx3(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	for _, title := range []string{"Refactor the parser", "Fix flaky upload test", "Release notes draft"} {
		if _, err := a.client.CreateThread(a.ctx, map[string]any{"title": title}); err != nil {
			t.Fatal(err)
		}
	}
	p.until(t, "rows", 10*time.Second, tt, func() bool { return len(a.ux3.order) >= 3 })
	tt.HoldModifiers(ui.Cmd)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for i := 0; i < 30; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "ux3-held-"+name)
	}
	want := a.ux3.order[1].Thread
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.current != want {
		t.Fatalf("⌘2 opened %q, want %q", a.current, want)
	}
	tt.HoldModifiers(0)

	// The socket drops: after the grace, Reconnecting….
	a.connected = false
	end := time.Now().Add(ux4ConnGrace + 300*time.Millisecond)
	for time.Now().Before(end) {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("Reconnecting…") {
		t.Fatalf("no Reconnecting… pill: %v", tt.Texts())
	}
	shot(t, tt, "ux4-reconnecting-dark")
}
