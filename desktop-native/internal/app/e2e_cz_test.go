//go:build e2e

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ECzCaret shoots the composer's custom caret: solid after typing,
// dimmed mid-blink, at rest, a key move's trail and a click's glide, light
// and dark.
func TestE2ECzCaret(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := cmpSlowLLM(t)
	prov := map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	}
	cmpE2EPost(t, "POST", base+"/api/providers", prov, 400, 409, 500)
	cmpE2EPost(t, "PUT", base+"/api/providers/fake", prov)
	cmpE2EPost(t, "PUT", base+"/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	tt.Move(700, 60)
	tt.Advance(500 * time.Millisecond)

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Advance(300 * time.Millisecond)
		tt.Type("hello caret world")
		tt.Frame()
		shot(t, tt, scheme+"-cz-caret-typed")
		tt.Advance(600 * time.Millisecond) // mid-blink: opacity .3
		shot(t, tt, scheme+"-cz-caret-dim")
		tt.Advance(9 * time.Second) // at rest: solid
		shot(t, tt, scheme+"-cz-caret-rest")
		tt.Key(ui.Super, ui.KeyLeft) // a long key move leaves a trail
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
		shot(t, tt, scheme+"-cz-caret-trail-40")
		tt.Advance(400 * time.Millisecond)
		st := a.czCaretOf()
		if !st.placed || !st.visible {
			t.Errorf("%s: caret not shown: placed %v visible %v", scheme, st.placed, st.visible)
		}
		if len(st.trails) != 0 {
			t.Errorf("%s: trail not gone after 440ms", scheme)
		}
		tt.Key(ui.Super, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
		tt.Advance(300 * time.Millisecond)
	}
}
