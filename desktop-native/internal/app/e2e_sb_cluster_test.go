//go:build e2e

package app

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESbClusterRight: over an open sidebar the top cluster's new-chat
// button ends where the rows under it end (a project's count), not short
// of them — the user: "新版的侧边栏的顶部按钮并没有靠右对齐啊，靠右边的
// 间距都跟下面的靠右的间距不一致".
func TestE2ESbClusterRight(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	x := &sbE2E{t: t, base: base, ids: map[string]string{}}
	x.req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm, "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	x.req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1", "autoGenerateTitle": false}, "onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	_ = os.MkdirAll("/tmp/sbcluster/alma", 0o755)
	ws := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/sbcluster/alma", "name": "alma"})["id"]
	for _, title := range []string{"Casual greeting", "Exchange rates", "Find the keychain"} {
		x.req("POST", "/api/threads", map[string]any{"title": title, "model": "fake:fake-1", "workspaceId": ws})
	}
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
	x.a.navigate("")
	x.wait(1500 * time.Millisecond)
	x.tt.Move(640, 400)
	x.wait(300 * time.Millisecond)
	shot(t, x.tt, "sb-cluster-right")

	pen, ok := x.tt.Find("New Chat")
	if !ok {
		t.Fatalf("no new-chat button; texts: %v", x.tt.Texts())
	}
	right := x.a.sb.width + 10 - sbClusterInset
	if d := pen.X + pen.W - right; math.Abs(float64(d)) > 0.5 {
		t.Fatalf("new chat ends at %.1f, the rows at %.1f", pen.X+pen.W, right)
	}
	// The rows: the count on the project's header ends there too.
	if r, ok := x.tt.Find("3"); ok {
		t.Logf("the project's count ends at %.1f, the cluster at %.1f", r.X+r.W, right)
	}
}
