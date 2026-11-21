//go:build e2e

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESbNarrowNew: with the sidebar at its narrowest, a project whose
// name is long still shows its New chat button inside the sidebar — the
// name used to push it past the edge (Discord: Sloan).
func TestE2ESbNarrowNew(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	x := &sbE2E{t: t, base: base, ids: map[string]string{}}
	x.req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm, "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	x.req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1", "autoGenerateTitle": false}, "onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	const name = "xinjiangchangji_VR_with_a_long_name"
	_ = os.MkdirAll("/tmp/sbnarrow/"+name, 0o755)
	ws := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/sbnarrow/" + name, "name": name})["id"]
	x.req("POST", "/api/threads", map[string]any{"title": "A chat", "model": "fake:fake-1", "workspaceId": ws})
	x.req("PUT", "/api/settings", map[string]any{"ui": map[string]any{"sidebarMode": "project"}})

	x.p = &pump{ch: make(chan func(), 4096)}
	x.a = New()
	x.a.post = x.p.post
	x.tt = ui.NewTester(x.a.View, 1280, 820)
	x.tt.SetScale(2)
	x.a.Connect(base)
	defer x.a.Close()
	x.p.until(t, "connect + threads", 20*time.Second, x.tt, func() bool {
		return x.a.connected && x.a.threadsReady && x.a.settingsTree != nil
	})
	x.a.sb.width = 200
	x.a.navigate("")
	x.wait(1200 * time.Millisecond)
	r, ok := x.tt.Find(name)
	if !ok {
		t.Fatal("no project header")
	}
	x.tt.Move(r.X+r.W/2, r.Y+r.H/2)
	x.wait(400 * time.Millisecond)
	shot(t, x.tt, "sb-narrow-new")
	// Find reports the label's natural width, not the ellipsized one, so
	// the shot is the check: name cut short, card and + inside the edge.
}
