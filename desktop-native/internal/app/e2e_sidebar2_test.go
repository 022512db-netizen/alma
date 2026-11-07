//go:build e2e

package app

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESidebar2 shoots what scratchpad sbref2.mjs shoots: the delete
// smoke, the project stagger, the scroll fades, the highlight sweep, the
// GTD sticky headers, the split and waiting lines (through faked hooks)
// and the relative times in EN/ZH/JA.
func TestE2ESidebar2(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	x := &sbE2E{t: t, base: base, ids: map[string]string{}}
	x.req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm, "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	x.req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1", "autoGenerateTitle": false}, "onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	wsA, _ := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/sbref/alma-app", "name": "alma-app"})["id"].(string)
	wsB, _ := x.req("POST", "/api/workspaces", map[string]any{"path": "/tmp/sbref/notes", "name": "notes"})["id"].(string)
	x.lblA, _ = x.req("POST", "/api/thread-labels", map[string]any{"name": "Work", "color": "#3b82f6"})["id"].(string)
	type seedRow struct {
		title, ws, status string
		labels            []string
	}
	var seed []seedRow
	for i := 1; i <= 24; i++ {
		ws, status := "", "inbox"
		if i%2 == 1 {
			ws = wsB
		}
		if i%3 == 0 {
			status = "todo"
		}
		seed = append(seed, seedRow{"Filler " + itoa(i), ws, status, nil})
	}
	seed = append(seed,
		seedRow{"Parser cleanup", wsA, "todo", []string{x.lblA}},
		seedRow{"Benchmark runs", wsA, "in_progress", []string{x.lblA}},
		seedRow{"Grocery list", wsB, "inbox", nil},
		seedRow{"Fix login bug", wsA, "todo", []string{x.lblA}},
		seedRow{"Design review notes", wsA, "inbox", nil},
		seedRow{"Reading notes", wsB, "inbox", nil},
		seedRow{"Refactor sidebar", wsA, "in_progress", nil},
		seedRow{"Plan the launch", wsA, "todo", []string{x.lblA}},
	)
	for _, s := range seed {
		body := map[string]any{"title": s.title, "model": "fake:fake-1"}
		if s.ws != "" {
			body["workspaceId"] = s.ws
		}
		id, _ := x.req("POST", "/api/threads", body)["id"].(string)
		x.ids[s.title] = id
		labels := s.labels
		if labels == nil {
			labels = []string{}
		}
		x.req("PUT", "/api/threads/"+id, map[string]any{"skipUpdatedAt": true, "metadata": map[string]any{"gtdStatus": s.status, "labelIds": labels}})
		time.Sleep(30 * time.Millisecond)
	}
	x.req("PUT", "/api/settings", map[string]any{"ui": map[string]any{"sidebarMode": "simple"}})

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
	x.wait(1500 * time.Millisecond)

	gtd := map[string]any{"gtdSidebarSections": map[string]any{"favorites": true, "inbox": true, "todo": true, "labels": map[string]any{}}}
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		sh := func(n string) { x.shot(scheme + "-" + n) }
		light := scheme == "light"
		mo := &x.a.sb.mo

		// ---------- Simple: fades ----------
		x.setMode("simple", nil)
		x.a.navigate("")
		x.reset()
		mo.simpleScroll.Y = 200
		x.wait(600 * time.Millisecond)
		sh("sb2-simple-scrolled")
		mo.simpleScroll.Y = math.MaxFloat32
		x.wait(600 * time.Millisecond)
		sh("sb2-simple-end")
		mo.simpleScroll.Y = 0
		x.wait(600 * time.Millisecond)
		if light {
			// ---------- delete smoke ----------
			x.hover("Grocery list")
			_, cy := x.at("Grocery list")
			bx := float32(257.6 - 4.8 - 10.25)
			x.tt.Move(bx, cy)
			x.wait(100 * time.Millisecond)
			x.tt.ClickAt(bx, cy)
			x.wait(400 * time.Millisecond)
			x.tt.ClickAt(bx, cy)
			x.tt.Frame()
			x.frames(scheme+"-sb2-smoke", []int{0, 150, 375, 600})
			x.reset()
			x.wait(800 * time.Millisecond)
			sh("sb2-smoke-after")
		}

		// ---------- Project: fades, stagger, highlight ----------
		x.setMode("project", nil)
		x.a.navigate("")
		x.reset()
		mo.projScroll.Y = 150
		x.wait(600 * time.Millisecond)
		sh("sb2-project-scrolled")
		mo.projScroll.Y = 0
		x.wait(600 * time.Millisecond)
		if light {
			x.hover("alma-app")
			x.wait(300 * time.Millisecond)
			x.click("alma-app", 0)
			x.tt.Frame()
			x.frames(scheme+"-sb2-proj-collapse", []int{40, 100, 160, 220})
			x.wait(600 * time.Millisecond)
			sh("sb2-proj-collapsed")
			x.click("alma-app", 0)
			x.tt.Frame()
			x.frames(scheme+"-sb2-proj-expand", []int{0, 60, 140, 240, 400})

			x.hover("alma-app")
			x.wait(400 * time.Millisecond)
			mo.hl = ""
			x.a.sbNewThreadIn(wsA)
			end := time.Now().Add(5 * time.Second)
			for mo.hl == "" && time.Now().Before(end) {
				select {
				case fn := <-x.p.ch:
					fn()
				default:
				}
				x.tt.Frame()
				time.Sleep(3 * time.Millisecond)
			}
			if mo.hl == "" {
				t.Logf("no highlight")
			}
			x.tt.Move(700, 400)
			x.tt.Frame()
			x.frames(scheme+"-sb2-highlight", []int{0, 250, 500, 750})
			x.wait(1200 * time.Millisecond)
			sh("sb2-highlight-after")
			x.a.navigate("")
			x.reset()
		}

		// ---------- GTD: sticky headers ----------
		x.setMode("gtd", gtd)
		x.a.navigate("")
		x.reset()
		for _, y := range []int{60, 400} {
			mo.gtdScroll.Y = float32(y)
			x.wait(600 * time.Millisecond)
			sh("sb2-gtd-scrolled-" + itoa(y))
		}
		mo.gtdScroll.Y = 0

		// ---------- split + waiting lines ----------
		x.sbFakeExtras(true)
		x.setMode("simple", nil)
		x.a.navigate("")
		x.reset()
		sh("sb2-extras-simple")
		if light {
			x.hover("Benchmark runs")
			x.wait(100 * time.Millisecond)
			sh("sb2-extras-split-hover")
			x.tt.Move(700, 400)
		}
		x.setMode("project", nil)
		x.a.navigate("")
		x.reset()
		sh("sb2-extras-project")
		x.setMode("gtd", gtd)
		x.a.navigate("")
		x.reset()
		sh("sb2-extras-gtd")
		x.sbFakeExtras(false)
	}

	// ---------- times in EN/ZH/JA ----------
	x.tt.SetDark(false)
	x.setMode("project", nil)
	for _, lang := range []string{"en", "zh-CN", "ja"} {
		x.req("PUT", "/api/settings", map[string]any{"general": map[string]any{"language": lang}})
		x.a.loadSettings(x.a.client)
		x.a.navigate("")
		x.reset()
		x.wait(500 * time.Millisecond)
		x.shot("light-sb2-times-" + lang)
		if t0 := x.a.threadByID(x.ids["Plan the launch"]); t0 != nil {
			var ch sbChronology
			_ = json.Unmarshal(t0.Metadata, &ch)
			t.Logf("times %s: %q", lang, sbTimeDetails(t0, &ch))
		}
		var rel []string
		for _, s := range x.tt.Texts() {
			if strings.Contains(s, ":") || strings.Contains(s, "：") {
				rel = append(rel, s)
			}
		}
		if len(rel) > 4 {
			rel = rel[:4]
		}
		t.Logf("rel %s: %q", lang, rel)
	}
	x.req("PUT", "/api/settings", map[string]any{"general": map[string]any{"language": "en"}})
	x.a.loadSettings(x.a.client)
	x.setMode("simple", nil)
}

// sbFakeExtras wires the split and waiting hooks as sbref2.mjs fakes the
// renderer's split trees and dialog bridges: Benchmark runs + Refactor
// sidebar in a row split, one approval on Fix login bug, two on Parser
// cleanup and a question on Reading notes.
// The chat chrome's drawings read its real split trees, so the fakes
// draw the sidebar's own lines; off puts the wired hooks back.
func (x *sbE2E) sbFakeExtras(on bool) {
	if !on {
		if r := x.sbHooks; r != nil {
			r()
			x.sbHooks = nil
		}
		return
	}
	if x.sbHooks == nil {
		sp, su, sc, sw, pl, ub := sbSplitPartners, sbSplitUngroupLabel, sbSplitClose, sbWaitingCounts, sbSplitPartnerLine, sbSplitUngroupButton
		x.sbHooks = func() {
			sbSplitPartners, sbSplitUngroupLabel, sbSplitClose, sbWaitingCounts, sbSplitPartnerLine, sbSplitUngroupButton = sp, su, sc, sw, pl, ub
		}
	}
	sbSplitPartnerLine, sbSplitUngroupButton = nil, nil
	pair := map[string]string{x.ids["Benchmark runs"]: "Refactor sidebar", x.ids["Refactor sidebar"]: "Benchmark runs"}
	sbSplitPartners = func(a *App, id string) (string, bool, bool) {
		s, ok := pair[id]
		return s, false, ok
	}
	sbSplitUngroupLabel = func(a *App, id string) (string, bool) {
		_, ok := pair[id]
		return "Ungroup split", ok
	}
	sbSplitClose = func(a *App, id string) {}
	sbWaitingCounts = func(a *App, id string) (int, int) {
		switch id {
		case x.ids["Fix login bug"]:
			return 1, 0
		case x.ids["Parser cleanup"]:
			return 2, 0
		case x.ids["Reading notes"]:
			return 0, 1
		}
		return 0, 0
	}
}
