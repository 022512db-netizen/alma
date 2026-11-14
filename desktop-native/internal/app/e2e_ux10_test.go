//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx10ModelError is a reply that fails: the provider refuses the
// key. The thread says what went wrong and offers a way on.
func TestE2EUx10ModelError(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"bad-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"message":"Incorrect API key provided: sk-bad. You can find your API key at https://example.com/keys.","type":"invalid_request_error","code":"invalid_api_key"}}`)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	llm := "http://" + ln.Addr().String() + "/v1"

	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "bad", "name": "Bad", "type": "custom", "apiKey": "sk-bad", "baseURL": llm,
		"enabled": true, "models": []string{"bad-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c := api.NewClient(base)
	if err := c.UpdateSettings(ctx, map[string]any{"chat": map[string]any{"defaultModel": "bad:bad-1"}}); err != nil {
		t.Fatal(err)
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	settle := func(d time.Duration) {
		end := tt.Now().Add(d)
		for tt.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	a.send("Say hi")
	p.until(t, "thread", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "failed", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && !a.generating[id] && len(ts.data.Messages) >= 1
	})
	settle(2 * time.Second)
	shot(t, tt, "ux10-1-error-light")
	t.Logf("texts: %q", tt.Texts())
	ts := a.states[id]
	if ts.lastErrKey != "bad" {
		t.Errorf("lastErrKey = %q, want the refusing provider", ts.lastErrKey)
	}
	has := func(s string) bool {
		for _, x := range tt.Texts() {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, s := range []string{"Retry", "Check API key"} {
		if !has(s) {
			t.Errorf("the error card has no %q", s)
		}
	}
	tt.SetDark(true)
	settle(800 * time.Millisecond)
	shot(t, tt, "ux10-2-error-dark")
	tt.SetDark(false)
	if err := tt.Click("Check API key"); err != nil {
		t.Fatal(err)
	}
	settle(300 * time.Millisecond)
	if !a.settingsOpen || a.settingsTab != "providers" || a.provState().active != "bad" {
		t.Errorf("Check API key: open=%v tab=%q active=%q", a.settingsOpen, a.settingsTab, a.provState().active)
	}
	a.settingsOpen = false
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "retried", 30*time.Second, tt, func() bool {
		return a.states[id].lastError != "" && !a.generating[id]
	})
	settle(500 * time.Millisecond)
	shot(t, tt, "ux10-3-retried")

	// The stash: Cmd+S puts a half-written message aside.
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	a.stash = stashState{loaded: true}
	a.draft[id] = "Draft about the deploy plan"
	settle(200 * time.Millisecond)
	tt.Key(ui.Super, ui.KeyS)
	settle(300 * time.Millisecond)
	if a.draft[id] != "" || len(a.stash.entries) != 1 {
		t.Fatalf("Cmd+S: draft %q, %d stashed", a.draft[id], len(a.stash.entries))
	}
	shot(t, tt, "ux10-4-stash-tab")
	a.draft[id] = "Another thought"
	settle(200 * time.Millisecond)
	tt.Key(ui.Super, ui.KeyS)
	settle(200 * time.Millisecond)
	tt.Key(ui.Super, ui.KeyS) // empty box, two entries: the list
	settle(300 * time.Millisecond)
	if !a.stash.open {
		t.Fatal("Cmd+S on an empty box did not open the list")
	}
	shot(t, tt, "ux10-5-stash-list")
	tt.SetDark(true)
	settle(300 * time.Millisecond)
	shot(t, tt, "ux10-6-stash-list-dark")
	tt.SetDark(false)
	if err := tt.Click("Restore stashed message: Draft about the deploy plan"); err != nil {
		t.Fatal(err)
	}
	settle(300 * time.Millisecond)
	if a.draft[id] != "Draft about the deploy plan" || a.stash.open || len(a.stash.entries) != 1 {
		t.Fatalf("restore: draft %q open=%v %d left", a.draft[id], a.stash.open, len(a.stash.entries))
	}
	shot(t, tt, "ux10-7-restored")

	// Leaving the thread with text in its box: the sidebar row says so.
	a.newChat()
	settle(400 * time.Millisecond)
	if !a.sbHasDraft(id) {
		t.Fatal("the left thread has no draft mark")
	}
	shot(t, tt, "ux10-8-sidebar-draft")
	tt.SetDark(true)
	settle(300 * time.Millisecond)
	shot(t, tt, "ux10-9-sidebar-draft-dark")
	tt.SetDark(false)

	// A two-finger swipe to the right goes back to the thread.
	if !a.canGoBack() {
		t.Fatal("no history to swipe back to")
	}
	for i := 0; i < 15; i++ {
		tt.Scroll(800, 400, -10, 0.3)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	settle(50 * time.Millisecond)
	if !a.swipe.tracking || a.swipe.progress < 1 {
		t.Fatalf("swipe: tracking=%v progress=%v", a.swipe.tracking, a.swipe.progress)
	}
	shot(t, tt, "ux10-10-swipe-armed")
	tt.Scroll(800, 400, 0, 0) // the fingers lift
	settle(400 * time.Millisecond)
	if a.current != id {
		t.Fatalf("swipe back: current = %q, want %q", a.current, id)
	}
	if a.swipe.shown {
		t.Error("the indicator stayed after the swipe")
	}
}
