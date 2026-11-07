//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EChatviewSplit shoots split panes as the scratchpad's
// cvsplit/ref.mjs shoots Electron: a pair side by side, one under the
// other, a nested column, the divider's hover fade (0/75/150ms), a resize
// in flight and settled, and a pane closed. It also checks the tree model
// and that the layout persists through cvLocal.
func TestE2EChatviewSplit(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	// cvLocal must not write into the machine's real config dir.
	local := filepath.Join(t.TempDir(), "native-local-storage.json")
	oldPath := cvLocalPath
	cvLocalPath = func() string { return local }
	defer func() { cvLocalPath = oldPath }()
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()

	cvSplitModelChecks(t)
	cvSplitMigrationChecks(t)

	llm := fakeLLM(t)
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		if body == nil {
			b = nil
		}
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	// ref.mjs seeds the same rows.
	at := func(sec int) string {
		return time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	thread := func(id, title string, sec int, user, reply string) map[string]any {
		msgs := []any{
			map[string]any{"id": id + "-1", "role": "user", "parts": []any{map[string]any{"type": "text", "text": user}},
				"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at(10)},
			map[string]any{"id": id + "-2", "role": "assistant", "parts": []any{map[string]any{"type": "step-start"},
				map[string]any{"type": "text", "text": reply, "state": "done"}},
				"_parentId": id + "-1", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": at(20)},
		}
		return map[string]any{"id": id, "title": title, "model": "fake:fake-1", "metadata": map[string]any{"activePath": []any{id + "-1", id + "-2"}},
			"createdAt": at(sec), "updatedAt": at(sec + 20), "messages": msgs}
	}
	req("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{
		thread("sp-a", "Alpha thread", 0, "What is a split pane?", "A split pane shows two conversations side by side, each with its own composer."),
		thread("sp-b", "Beta thread", 100, "Plan the trip to Kyoto", "Day one: Fushimi Inari early, then Gion in the evening."),
		thread("sp-c", "Gamma thread", 200, "Summarize the meeting", "The team agreed to ship on Friday."),
	}}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != "" && a.threadByID("sp-c") != nil
	})
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	step := func(d time.Duration) {
		for ; d > 0; d -= 4 * time.Millisecond {
			tt.Advance(min(d, 4*time.Millisecond))
			tt.Frame()
		}
	}
	panesLoaded := func(ids ...string) {
		p.until(t, "panes", 10*time.Second, tt, func() bool {
			for _, id := range ids {
				if ts := a.states[id]; ts == nil || ts.data == nil {
					return false
				}
			}
			return true
		})
	}
	open := func(tree string, ids ...string) {
		a.cvSplitSet(cvSplitParse(tree))
		a.navigate("sp-a")
		panesLoaded(ids...)
		settle(1200 * time.Millisecond)
		tt.Move(10, 400)
		settle(400 * time.Millisecond)
	}
	const (
		right  = `[{"axis":"row","children":["sp-a","sp-b"],"ratios":[0.5,0.5]}]`
		bottom = `[{"axis":"column","children":["sp-a","sp-b"],"ratios":[0.5,0.5]}]`
		nested = `[{"axis":"row","children":["sp-a",{"axis":"column","children":["sp-b","sp-c"],"ratios":[0.5,0.5]}],"ratios":[0.5,0.5]}]`
	)

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		a.sidebarShown = true
		a.navigate("")
		settle(600 * time.Millisecond)

		open(right, "sp-a", "sp-b")
		shot(t, tt, name("sp-1-right"))
		if !tt.HasText("Day one: Fushimi Inari early, then Gion in the evening.") {
			t.Fatalf("%s: the split pane does not show its thread", scheme)
		}

		// The divider: hover fade, then a 150px drag left.
		b := a.cvs.trees[0]
		dx := b.x + float32(b.ratios[0])*b.w + 0.4
		dy := b.y + b.h/2
		tt.Move(dx, dy)
		tt.Frame()
		shot(t, tt, name("sp-4-hover-0"))
		step(75 * time.Millisecond)
		shot(t, tt, name("sp-4-hover-75"))
		step(400 * time.Millisecond)
		shot(t, tt, name("sp-4-hover-150"))
		if tt.Cursor() != ui.CursorResizeColumn {
			t.Errorf("%s: divider cursor = %v", scheme, tt.Cursor())
		}
		tt.Press(dx, dy)
		tt.Frame()
		for i := 1; i <= 10; i++ {
			tt.Move(dx-15*float32(i), dy)
			step(16 * time.Millisecond)
		}
		settle(300 * time.Millisecond)
		shot(t, tt, name("sp-5-resizing"))
		tt.Release(dx-150, dy)
		tt.Frame()
		tt.Move(10, 400)
		settle(500 * time.Millisecond)
		shot(t, tt, name("sp-5b-resized"))
		if raw, _ := cvLocalGet(cvSplitTreesKey); raw == right {
			t.Errorf("%s: the resize did not persist: %s", scheme, raw)
		} else {
			t.Logf("%s resized: %s", scheme, raw)
		}

		open(bottom, "sp-a", "sp-b")
		shot(t, tt, name("sp-2-bottom"))

		open(nested, "sp-a", "sp-b", "sp-c")
		shot(t, tt, name("sp-3-nested"))
		if title, column, ok := a.cvSplitPartners("sp-b"); !ok || !column || title != "Alpha thread · Gamma thread" {
			t.Errorf("partners(sp-b) = %q %v %v", title, column, ok)
		}
		if l, ok := a.cvSplitUngroupLabel("sp-c"); !ok || l != "Leave split group" {
			t.Errorf("ungroup label = %q %v", l, ok)
		}

		open(right, "sp-a", "sp-b")
		if err := tt.Click("Close split"); err != nil {
			// The close button is icon-only: click it where it sits.
			b := a.cvs.trees[0]
			tt.ClickAt(b.x+b.w-39-9.75, b.y+14.625)
		}
		tt.Move(10, 400)
		settle(600 * time.Millisecond)
		shot(t, tt, name("sp-6-closed"))
		if raw, ok := cvLocalGet(cvSplitTreesKey); ok {
			t.Errorf("%s: after close, trees = %s (want the key removed)", scheme, raw)
		}

		// The sidebar agent's entry point.
		a.cvOpenSplit("sp-c", "bottom")
		settle(300 * time.Millisecond)
		if raw, _ := cvLocalGet(cvSplitTreesKey); raw != `[{"axis":"column","children":["sp-a","sp-c"],"ratios":[0.5,0.5]}]` {
			t.Errorf("cvOpenSplit: %s", raw)
		}
		a.cvSplitClose("sp-c")
		settle(200 * time.Millisecond)
	}
}

// cvSplitMigrationChecks covers chatSplitTrees.ts's conversions of the
// flat groups and the pair map, and loadInitial converting them once.
func cvSplitMigrationChecks(t *testing.T) {
	enc := func(trees []*cvSplitBranch) string {
		if len(trees) == 0 {
			return "[]"
		}
		return cvSplitJSON(trees)
	}
	if got := enc(cvSplitFromFlat(`[{"axis":"row","panes":["a","b","c"],"ratios":[0.3,0.4,0.3]},{"bad":true}]`)); got != `[{"axis":"row","children":["a","b","c"],"ratios":[0.3,0.4,0.3]}]` {
		t.Errorf("flat groups: %s", got)
	}
	if got := enc(cvSplitFromPairs(`{"a":{"partnerId":"b","side":"left","ratio":0.6},"c":{"partnerId":"d","side":"bottom"},"b":{"partnerId":"a","side":"right"},"e":7}`)); got != `[{"axis":"row","children":["b","a"],"ratios":[0.4,0.6]},{"axis":"column","children":["c","d"],"ratios":[0.5,0.5]}]` {
		t.Errorf("legacy pairs: %s", got)
	}
	for _, bad := range []string{"", "x", "[]", "{}", `{"a":{"partnerId":"a","side":"left"}}`, `{"a":{"partnerId":"b","side":"up"}}`} {
		if got := cvSplitFromPairs(bad); len(got) != 0 {
			t.Errorf("legacy pairs %q: %s", bad, enc(got))
		}
	}
	reset := func(m map[string]string) {
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = true, m
		cvLocal.mu.Unlock()
	}
	// The flat groups win over the pairs; both are removed.
	reset(map[string]string{cvSplitFlatKey: `[{"axis":"row","panes":["a","b"]}]`, cvSplitLegacyKey: `{"x":{"partnerId":"y","side":"top"}}`})
	a := &App{}
	a.cvSplitLoad()
	if got := enc(a.cvs.trees); got != `[{"axis":"row","children":["a","b"],"ratios":[0.5,0.5]}]` {
		t.Errorf("load flat: %s", got)
	}
	raw, _ := cvLocalGet(cvSplitTreesKey)
	_, fl := cvLocalGet(cvSplitFlatKey)
	_, lg := cvLocalGet(cvSplitLegacyKey)
	if raw != `[{"axis":"row","children":["a","b"],"ratios":[0.5,0.5]}]` || fl || lg {
		t.Errorf("load flat stored %q flat=%v pairs=%v", raw, fl, lg)
	}
	// The pairs alone convert too.
	reset(map[string]string{cvSplitLegacyKey: `{"x":{"partnerId":"y","side":"top","ratio":0.25}}`})
	a = &App{}
	a.cvSplitLoad()
	if got := enc(a.cvs.trees); got != `[{"axis":"column","children":["y","x"],"ratios":[0.75,0.25]}]` {
		t.Errorf("load pairs: %s", got)
	}
	if _, lg := cvLocalGet(cvSplitLegacyKey); lg {
		t.Error("load pairs left the old key")
	}
	// The current key wins and the older ones are not read.
	reset(map[string]string{cvSplitTreesKey: `[{"axis":"column","children":["p","q"]}]`, cvSplitFlatKey: `[{"axis":"row","panes":["a","b"]}]`})
	a = &App{}
	a.cvSplitLoad()
	if got := enc(a.cvs.trees); got != `[{"axis":"column","children":["p","q"],"ratios":[0.5,0.5]}]` {
		t.Errorf("load current: %s", got)
	}
	// An emptied layout removes its key.
	a.cvSplitSet(nil)
	if _, ok := cvLocalGet(cvSplitTreesKey); ok {
		t.Error("empty set kept the key")
	}
	reset(map[string]string{})
}

// cvSplitModelChecks covers lib/chatSplit.ts's model cases.
func cvSplitModelChecks(t *testing.T) {
	enc := func(trees []*cvSplitBranch) string {
		nodes := make([]cvSplitNode, len(trees))
		for i, b := range trees {
			nodes[i] = cvSplitNode{br: b}
		}
		raw, _ := json.Marshal(nodes)
		return string(raw)
	}
	var trees []*cvSplitBranch
	trees = cvSplitInsert(trees, "a", "b", "right")
	trees = cvSplitInsert(trees, "b", "c", "right")
	if got := enc(trees); got != `[{"axis":"row","children":["a","b","c"],"ratios":[0.33333333333333337,0.33333333333333337,0.3333333333333333]}]` {
		t.Errorf("insert along: %s", got)
	}
	trees = cvSplitInsert(trees, "c", "d", "bottom")
	if got := enc(trees); got != `[{"axis":"row","children":["a","b",{"axis":"column","children":["c","d"],"ratios":[0.5,0.5]}],"ratios":[0.33333333333333337,0.33333333333333337,0.3333333333333333]}]` {
		t.Errorf("insert across: %s", got)
	}
	trees = cvSplitRemove(trees, "c")
	if got := enc(trees); got != `[{"axis":"row","children":["a","b","d"],"ratios":[0.33333333333333337,0.33333333333333337,0.3333333333333333]}]` {
		t.Errorf("remove collapses: %s", got)
	}
	trees = cvSplitRemove(cvSplitRemove(trees, "a"), "b")
	if len(trees) != 0 {
		t.Errorf("dissolve: %s", enc(trees))
	}
	if got := cvSplitParse(`[{"axis":"row","children":["a","a"]},{"axis":"row","children":["x",{"axis":"row","children":["y","z"]}]},{"axis":"column","children":["p","q"],"ratios":[1,3]}]`); enc(got) != `[{"axis":"column","children":["p","q"],"ratios":[0.25,0.75]}]` {
		t.Errorf("parse: %s", enc(got))
	}
	r := cvSplitResize(nil, []float64{0.5, 0.5}, 0, -0.45, 1000, 227.5)
	if r[0] < 0.2274 || r[0] > 0.2276 {
		t.Errorf("resize clamps: %v", r)
	}
	if z := cvSplitZoneAt(10, 300, 800, 600, [4]bool{true, true, true, true}); z != "left" {
		t.Errorf("zone left: %q", z)
	}
	if z := cvSplitZoneAt(400, 300, 800, 600, [4]bool{true, true, true, true}); z != "" {
		t.Errorf("zone middle: %q", z)
	}
	if s, e := cvSplitVisibleRange(5, 4, 3); s != 2 || e != 5 {
		t.Errorf("visible range: %d %d", s, e)
	}
}
