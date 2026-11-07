//go:build e2e

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESidebarCv shoots the chat chrome's pieces mounted in the sidebar
// (sidebar_cvhooks.go): a real split's partner line and ungroup button,
// the Update Badge and the Christmas snow, in each mode and scheme.
func TestE2ESidebarCv(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	x := &sbE2E{t: t, base: base, ids: map[string]string{}}
	x.req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm, "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	x.req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1", "autoGenerateTitle": false}, "onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	ws, _ := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/sbref/alma-app", "name": "alma-app"})["id"].(string)
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	x.req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{map[string]any{
		"id": "sbcv-xmas", "title": "Xmas thread", "model": "fake:fake-1", "workspaceId": ws, "metadata": map[string]any{"activePath": []any{"sbcv-x1", "sbcv-x2"}},
		"createdAt": at(0), "updatedAt": at(20), "messages": []any{
			map[string]any{"id": "sbcv-x1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "Is it Christmas?"}},
				"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at(10)},
			map[string]any{"id": "sbcv-x2", "role": "assistant", "parts": []any{map[string]any{"type": "step-start"},
				map[string]any{"type": "text", "text": "Merry Christmas! <--Christmas-->", "state": "done"}},
				"_parentId": "sbcv-x1", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": at(20)},
		}}}}})
	for _, title := range []string{"Benchmark runs", "Refactor sidebar", "Grocery list"} {
		id, _ := x.req("POST", "/api/threads", map[string]any{"title": title, "model": "fake:fake-1", "workspaceId": ws})["id"].(string)
		x.ids[title] = id
		time.Sleep(30 * time.Millisecond)
	}
	x.req("PUT", "/api/settings", map[string]any{"ui": map[string]any{"sidebarMode": "simple"}})

	cvLocalPath = func() string { return filepath.Join(t.TempDir(), "local.json") }
	cvXmasNow = func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local) }
	aboutUpd = aboutUpdate{status: "update-available", version: "9.9.9"}
	defer func() { aboutUpd = aboutUpdate{} }()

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
	x.wait(1000 * time.Millisecond)

	// A real split: Refactor sidebar beside Benchmark runs.
	x.a.navigate(x.ids["Benchmark runs"])
	x.wait(800 * time.Millisecond)
	x.a.cvOpenSplit(x.ids["Refactor sidebar"], "right")
	x.wait(600 * time.Millisecond)
	if _, _, ok := sbSplitPartners(x.a, x.ids["Benchmark runs"]); !ok {
		t.Fatal("the split has no partners")
	}
	if _, ok := x.tt.Find("Update"); !ok {
		t.Error("no Update Badge in the footer")
	}

	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		for _, mode := range []string{"simple", "project", "gtd"} {
			x.setMode(mode, nil)
			x.wait(600 * time.Millisecond)
			x.hover("Benchmark runs")
			x.wait(400 * time.Millisecond)
			x.shot(scheme + "-sbcv-split-" + mode)
		}
	}
	x.tt.SetDark(false)

	// Ungroup from the row's button.
	x.setMode("simple", nil)
	x.wait(400 * time.Millisecond)
	x.hover("Benchmark runs")
	x.wait(400 * time.Millisecond)
	if err := x.tt.Click("Ungroup split"); err != nil {
		t.Errorf("ungroup: %v", err)
	}
	x.wait(400 * time.Millisecond)
	if x.a.sbInSplit(x.ids["Benchmark runs"]) {
		t.Error("the row's ungroup button left the split in place")
	}

	// Snow over the card while the Christmas thread is open.
	x.a.navigate("sbcv-xmas")
	x.wait(2500 * time.Millisecond)
	if !x.a.cvIsSnowing() {
		t.Fatal("the Christmas thread is not snowing")
	}
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		for _, mode := range []string{"simple", "project"} {
			x.setMode(mode, nil)
			x.wait(800 * time.Millisecond)
			x.shot(scheme + "-sbcv-snow-" + mode)
		}
	}
}
