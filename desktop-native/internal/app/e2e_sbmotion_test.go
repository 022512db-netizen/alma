//go:build e2e

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// sbmoE2E seeds what TestE2ESidebar2 seeds (24 fillers over two
// projects, then the named threads) and connects an App to it.
func sbmoE2E(t *testing.T) *sbE2E {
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
	x.ids["wsA"], x.ids["wsB"] = wsA, wsB
	type seedRow struct{ title, ws string }
	var seed []seedRow
	for i := 1; i <= 24; i++ {
		ws := ""
		if i%2 == 1 {
			ws = wsB
		}
		seed = append(seed, seedRow{"Filler " + itoa(i), ws})
	}
	for _, s := range []string{"Parser cleanup", "Benchmark runs", "Grocery list", "Fix login bug", "Design review notes", "Reading notes", "Refactor sidebar", "Plan the launch"} {
		ws := wsA
		if s == "Grocery list" || s == "Reading notes" {
			ws = wsB
		}
		seed = append(seed, seedRow{s, ws})
	}
	for _, s := range seed {
		body := map[string]any{"title": s.title, "model": "fake:fake-1"}
		if s.ws != "" {
			body["workspaceId"] = s.ws
		}
		id, _ := x.req("POST", "/api/threads", body)["id"].(string)
		x.ids[s.title] = id
		time.Sleep(30 * time.Millisecond)
	}
	x.req("PUT", "/api/settings", map[string]any{"ui": map[string]any{"sidebarMode": "simple"}})

	x.p = &pump{ch: make(chan func(), 4096)}
	x.a = New()
	x.a.post = x.p.post
	x.tt = ui.NewTester(x.a.View, 1280, 820)
	x.tt.SetScale(2)
	x.a.Connect(base)
	t.Cleanup(x.a.Close)
	x.p.until(t, "connect + threads", 20*time.Second, x.tt, func() bool {
		return x.a.connected && x.a.threadsReady && x.a.settingsTree != nil
	})
	x.wait(1500 * time.Millisecond)
	return x
}

// sbmoUntil pumps the server's replies on frames that keep the animation
// clock still, until cond holds.
func (x *sbE2E) sbmoUntil(what string, cond func() bool) {
	end := time.Now().Add(8 * time.Second)
	for !cond() {
		if time.Now().After(end) {
			x.t.Logf("timed out waiting for %s", what)
			return
		}
		select {
		case fn := <-x.p.ch:
			fn()
		default:
		}
		x.tt.Frame()
		time.Sleep(3 * time.Millisecond)
	}
	x.tt.Frame()
}

// TestE2ESbMotionSimple shoots the Simple list's rows mid-motion: a
// delete's smoke and fold, a row removed elsewhere fading and folding, a
// new chat unfolding, a batch delete's staggered smoke.
func TestE2ESbMotionSimple(t *testing.T) {
	x := sbmoE2E(t)
	mo := &x.a.sb.mo
	targets := map[string][5]string{
		"light": {"Grocery list", "Design review notes", "Benchmark runs", "Parser cleanup", "Filler 24"},
		"dark":  {"Filler 23", "Filler 22", "Filler 21", "Filler 20", "Filler 19"},
	}
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		tg := targets[scheme]
		x.setMode("simple", nil)
		x.a.navigate("")
		x.reset()
		x.shot(scheme + "-sbmo-simple-rest")

		// A delete from the row's button: the smoke, its height folding
		// from 550ms.
		x.hover(tg[0])
		_, cy := x.at(tg[0])
		bx := float32(257.6 - 4.8 - 10.25)
		x.tt.Move(bx, cy)
		x.wait(100 * time.Millisecond)
		x.tt.ClickAt(bx, cy)
		x.wait(400 * time.Millisecond)
		x.tt.ClickAt(bx, cy)
		x.tt.Frame()
		x.tt.Move(700, 400)
		x.frames(scheme+"-sbmo-smoke", []int{0, 200, 450, 600, 680, 760})

		// Removed elsewhere (another window, the server): fade, lift, fold.
		id := x.ids[tg[1]]
		x.req("DELETE", "/api/threads/"+id, nil)
		x.sbmoUntil("the removal", func() bool { return mo.hasGhost(id) })
		x.frames(scheme+"-sbmo-leave", []int{0, 80, 160, 220, 280, 340})

		// A new chat joins at the top and unfolds.
		title := "Fresh idea " + scheme
		x.req("POST", "/api/threads", map[string]any{"title": title, "model": "fake:fake-1"})
		x.sbmoUntil("the new chat", func() bool { return len(mo.x.enter) > 0 })
		x.frames(scheme+"-sbmo-enter", []int{0, 40, 80, 140, 220})

		// A batch delete of three rows: smoke 30ms apart.
		x.a.selected = map[string]bool{}
		for _, s := range tg[2:] {
			x.a.selected[x.ids[s]] = true
		}
		x.a.sbmoBatchDelete()
		x.a.selectMode, x.a.selected = false, map[string]bool{}
		x.a.sbTouch()
		x.tt.Frame()
		x.frames(scheme+"-sbmo-batch", []int{0, 120, 300, 500, 650, 820})
		x.wait(400 * time.Millisecond)
		x.shot(scheme + "-sbmo-batch-after")
		for _, s := range tg[2:] {
			if x.a.threadByID(x.ids[s]) != nil {
				t.Errorf("%s: %q survived the batch delete", scheme, s)
			}
		}
	}
}

// TestE2ESbMotionProject shoots Project mode's motion and polish: a row
// leaving and joining, the pinned header (and its fold) while scrolled,
// the relative times in EN/ZH/JA.
func TestE2ESbMotionProject(t *testing.T) {
	x := sbmoE2E(t)
	mo := &x.a.sb.mo
	s := &x.a.sb
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		x.setMode("project", nil)
		x.a.navigate("")
		x.reset()
		x.shot(scheme + "-sbmo-proj-rest")

		// The pinned header, at a few scroll offsets, then with the fold
		// of a project listed whole.
		for _, y := range []float32{20, 120, 300} {
			mo.projScroll.Y = y
			x.wait(300 * time.Millisecond)
			x.shot(scheme + "-sbmo-proj-sticky-" + itoa(int(y)))
			t.Logf("%s y=%v sticky=%q", scheme, y, mo.x.sticky)
		}
		mo.projScroll.Y = 0
		x.wait(300 * time.Millisecond)
		s.projRevealed[x.ids["wsB"]] = true
		s.proj.rev++
		x.wait(300 * time.Millisecond)
		for _, y := range []float32{260, 420} {
			mo.projScroll.Y = y
			x.wait(300 * time.Millisecond)
			x.shot(scheme + "-sbmo-proj-sticky-fold-" + itoa(int(y)))
			t.Logf("%s fold y=%v sticky=%q", scheme, y, mo.x.sticky)
		}
		if scheme == "light" {
			// The fold under the pinned header shows recent again.
			if r, ok := x.tt.Find(i18n.T("sidebar.project.showRecent", "Show recent only")); ok {
				x.tt.Move(r.X+r.W/2, r.Y+r.H/2)
				x.wait(200 * time.Millisecond)
				x.shot(scheme + "-sbmo-proj-sticky-fold-hover")
			}
		}
		s.projRevealed[x.ids["wsB"]] = false
		s.proj.rev++
		mo.projScroll.Y = 0
		x.a.sb.projList.ScrollTo(0, ui.Start)
		x.wait(400 * time.Millisecond)

		// A row removed elsewhere, and a new one joining its project.
		victim := map[string]string{"light": "Fix login bug", "dark": "Design review notes"}[scheme]
		id := x.ids[victim]
		x.req("DELETE", "/api/threads/"+id, nil)
		x.sbmoUntil("the removal", func() bool { return mo.hasGhost(id) })
		x.frames(scheme+"-sbmo-proj-leave", []int{0, 80, 160, 240, 340})
		x.req("POST", "/api/threads", map[string]any{"title": "Fresh project idea " + scheme, "model": "fake:fake-1", "workspaceId": x.ids["wsA"]})
		x.sbmoUntil("the new chat", func() bool { return len(mo.x.enter) > 0 })
		x.frames(scheme+"-sbmo-proj-enter", []int{0, 40, 80, 140, 220})
	}

	// Relative times in the three languages.
	x.tt.SetDark(false)
	for _, lang := range []string{"en", "zh-CN", "ja"} {
		x.req("PUT", "/api/settings", map[string]any{"general": map[string]any{"language": lang}})
		x.a.loadSettings(x.a.client)
		x.a.navigate("")
		x.reset()
		x.wait(500 * time.Millisecond)
		x.shot("light-sbmo-times-" + lang)
		var rel []string
		for _, s := range x.tt.Texts() {
			if strings.Contains(s, ": ") || strings.Contains(s, "：") {
				rel = append(rel, s)
			}
		}
		t.Logf("rel %s: %q", lang, rel[:min(len(rel), 3)])
	}
	x.req("PUT", "/api/settings", map[string]any{"general": map[string]any{"language": "en"}})
	x.a.loadSettings(x.a.client)
}

// TestE2ESbMotionBadges shoots the footer badges: the plugin badge full
// and compact (an app update showing, the sidebar under 300), in Simple
// and Project mode.
func TestE2ESbMotionBadges(t *testing.T) {
	x := sbmoE2E(t)
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	artPrefSet(sbPluginBadgePref, true) // the badge is off by default
	aboutUpd = aboutUpdate{status: "update-available", version: "9.9.9"}
	defer func() { aboutUpd = aboutUpdate{} }()
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		for _, mode := range []string{"simple", "project"} {
			x.setMode(mode, nil)
			x.a.navigate("")
			x.reset()
			for _, w := range []float32{256, 320} {
				x.a.sb.width = w
				x.a.sb.proj.pluginN = 3
				x.wait(300 * time.Millisecond)
				x.a.sb.proj.pluginN = 3
				x.tt.Frame()
				x.shot(scheme + "-sbmo-badge-" + mode + "-" + itoa(int(w)))
			}
			if scheme == "light" {
				aboutUpd = aboutUpdate{}
				x.a.sb.width = 256
				x.a.sb.proj.pluginN = 3
				x.wait(200 * time.Millisecond)
				x.a.sb.proj.pluginN = 3
				x.tt.Frame()
				x.shot(scheme + "-sbmo-badge-" + mode + "-noupdate-256")
				aboutUpd = aboutUpdate{status: "update-available", version: "9.9.9"}
			}
		}
		x.a.sb.width = 256
	}
}
