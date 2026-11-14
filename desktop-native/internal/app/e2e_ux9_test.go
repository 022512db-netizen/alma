//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx9Tour walks the everyday screens — home, a thread with a reply,
// the sidebar under the pointer, the palette — in light and dark, for the
// UX review; it checks the long-title tooltip on the way.
func TestE2EUx9Tour(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c := api.NewClient(base)
	if err := c.UpdateSettings(ctx, map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	long := "Investigate why the release pipeline cancels the macOS publish step when two tags land close together"
	for _, title := range []string{"Plan the trip to Kyoto", long, "Refactor the settings page"} {
		if _, err := c.CreateThread(ctx, map[string]any{"title": title}); err != nil {
			t.Fatal(err)
		}
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != "" && len(a.threads) >= 3
	})
	// The tester's clock, not the wall's: a headless frame can take 200ms,
	// and fades (the reply's words, 600ms) must finish as they would.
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
	settle(800 * time.Millisecond)
	shot(t, tt, "ux9-1-home-light")

	// The long title, hovered: its whole text in a tooltip.
	r, ok := tt.Find(long)
	if !ok {
		t.Fatalf("no long row: %q", tt.Texts())
	}
	before := len(tt.FindAll(long))
	tt.Move(r.X+20, r.Y+r.H/2)
	settle(1200 * time.Millisecond)
	shot(t, tt, "ux9-2-sidebar-hover")
	if len(tt.FindAll(long)) <= before {
		t.Errorf("no tooltip with the whole title")
	}
	tt.Move(700, 400)

	a.send("Say hi")
	p.until(t, "thread", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "reply", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil || a.generating[id] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "fmt.Println") {
				return true
			}
		}
		return false
	})
	settle(1500 * time.Millisecond)
	shown := time.Now()
	p.until(t, "reply rendered whole", 15*time.Second, tt, func() bool {
		tt.Advance(16 * time.Millisecond)
		return tt.HasText("alpha") && tt.HasText("beta")
	})
	t.Logf("reply rendered whole %v after settling", time.Since(shown))
	shot(t, tt, "ux9-3-thread-light")
	settle(4 * time.Second)
	shot(t, tt, "ux9-3b-thread-light-later")
	// No tool-model reminder over a conversation.
	if tt.HasText("Tool model not configured") {
		t.Error("the tool-model reminder covers the thread")
	}
	tt.SetDark(true)
	settle(800 * time.Millisecond)
	shot(t, tt, "ux9-4-thread-dark")

	tt.Key(ui.Cmd, ui.KeyF)
	settle(600 * time.Millisecond)
	shot(t, tt, "ux9-5-palette-dark")
	tt.Key(0, ui.KeyEscape)
	settle(400 * time.Millisecond)
	a.navigate("")
	settle(800 * time.Millisecond)
	shot(t, tt, "ux9-6-home-dark")
	// On home it sits under the header, clear of the composer.
	if r, ok := tt.Find("Tool model not configured"); !ok || r.Y > 120 {
		t.Errorf("reminder at %v (found %v), want under the header", r, ok)
	}

	// Dismissed once, it stays dismissed for the next launch.
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	settle(400 * time.Millisecond)
	b := New()
	b.toolModelKnown = true
	tb := ui.NewTester(b.View, 1280, 820)
	tb.Frame()
	if !b.toolModelDismissed {
		t.Error("the dismissal did not outlive the app")
	}
}
