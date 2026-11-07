//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EPal shoots the more menu (open, item hover, the fade in and
// out) and the command palette (fade in, open, a query), light and dark,
// as the Electron references (scratchpad pal-ref.mjs) do.
func TestE2EPal(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	ctx := context.Background()
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": "http://127.0.0.1:9/v1",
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
	// The prompt apps list (Manage Prompt Apps) loads on the first open.
	cx, cy := float32(15.625+22.75/2), float32(781.625+22.75/2)
	tt.Move(cx, cy)
	p.until(t, "prompt apps", 10*time.Second, tt, func() bool { return a.menus.appsLoaded })
	tt.Move(700, 400)
	tt.Advance(time.Second)

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		sh := func(name string) { shot(t, tt, scheme+"-"+name) }
		tt.Advance(500 * time.Millisecond)
		sh("1-home")
		tt.Move(cx, cy)
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		sh("m4-in-50")
		tt.Advance(50 * time.Millisecond)
		sh("m4-in-100")
		tt.Advance(600 * time.Millisecond)
		sh("m1-more")
		tt.Move(41.5+45.9375/2, 699.515625+16.25/2)
		tt.Advance(400 * time.Millisecond)
		sh("m2-item-hover")
		tt.Move(700, 400)
		tt.Advance(pmCloseDelay)
		tt.Advance(50 * time.Millisecond)
		sh("m3-out-50")
		tt.Advance(50 * time.Millisecond)
		sh("m3-out-100")
		tt.Advance(time.Second)
		sh("m5-closed")
		tt.Key(ui.Super, ui.KeyF)
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		sh("p1-in-50")
		tt.Advance(50 * time.Millisecond)
		sh("p1-in-100")
		tt.Advance(600 * time.Millisecond)
		sh("p2-open")
		tt.Type("set")
		tt.Advance(1200 * time.Millisecond)
		sh("p3-query")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(500 * time.Millisecond)
	}
}
