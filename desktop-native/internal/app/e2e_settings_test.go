//go:build e2e

package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2ESettings shoots the Settings window as scripts/reference.mjs
// shoots the Electron one: s-general, every tab s-00…, s-hover, s-search.
func TestE2ESettings(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	// The same fake provider TestE2E and the reference run add (a second
	// create of the same id is refused, which is fine).
	llm := fakeLLM(t)
	body := fmt.Sprintf(`{"id":"fake","name":"Fake","type":"custom","apiKey":"x","baseURL":%q,"enabled":true,"models":["fake-1"],"apiFormat":"openai-chat"}`, llm)
	if resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader([]byte(body))); err == nil {
		resp.Body.Close()
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "settings + models", 20*time.Second, tt, func() bool {
		return a.settingsTree != nil && len(a.models) > 0 && a.sw.providersAsked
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
	settle(1500 * time.Millisecond)
	shot(t, tt, "s-general")
	// ALMA_E2E_TABS=chat,mcp shoots only those tabs (still as s-NN).
	only := map[string]bool{}
	for _, id := range strings.Split(os.Getenv("ALMA_E2E_TABS"), ",") {
		if id != "" {
			only[id] = true
		}
	}
	scrolled := float32(0)
	navTo := func(d float32) {
		if d -= scrolled; d != 0 {
			tt.Scroll(100, 400, 0, d)
			scrolled += d
		}
	}
	visitedActivity, seeded := false, false
	for i, tab := range settingsTabs {
		if len(only) > 0 && !only[tab.id] {
			continue
		}
		// Activity Recorder writes its defaults on mount, so the reference
		// window is dirty from that tab on; a filtered run passes by it too.
		if tab.id != "activity" && !visitedActivity && i > settingsTabIndex("activity") {
			a.sw.tab = "activity"
			settle(300 * time.Millisecond)
		}
		visitedActivity = visitedActivity || tab.id == "activity" || i > settingsTabIndex("activity")
		if (tab.id == "data" || tab.id == "usage") && !seeded {
			// The reference run had sent a chat before it opened Settings:
			// Data counts its rearview entry, Usage its tokens.
			seeded = true
			e2eSettingsSeedTurn(t, a, p, tt, base)
		}
		a.sw.tab = tab.id
		was := scrolled
		navTo(refNavScroll[i])
		tt.Move(1, 1) // off every control: no hover in the shot
		if scrolled != was {
			// Playwright's scroll into view shows no overlay bar; the
			// tester's wheel does, for a second and a 300ms fade.
			settle(1400 * time.Millisecond)
		}
		settle(600 * time.Millisecond)
		if tab.id == "mcp" {
			// The reference shoots the marketplace once its list is in.
			p.until(t, "mcp marketplace", 20*time.Second, tt, func() bool {
				st := pageState[mcState](&a.sw, "mcp")
				return st != nil && !st.mkLoading && !st.mkValidating
			})
			settle(400 * time.Millisecond)
		}
		shot(t, tt, fmt.Sprintf("s-%02d", i))
	}
	a.sw.tab = "general"
	navTo(0)
	settle(400 * time.Millisecond)
	if r, ok := tt.Find(settingsTabs[2].name()); ok {
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
	}
	settle(400 * time.Millisecond)
	shot(t, tt, "s-hover")
	a.sw.search = "net"
	settle(500 * time.Millisecond)
	shot(t, tt, "s-search")
}

// refNavScroll is how far the Electron reference's section list is
// scrolled in light-s-NN, by tab index: Playwright scrolls each clicked
// nav row into view. Derived from the ref4 DOM dumps (nav label y in s-00
// minus its y in s-NN).
var refNavScroll = map[int]float32{17: 20, 18: 367, 19: 367, 20: 367, 21: 367, 22: 367, 23: 367, 24: 367, 25: 367, 26: 367, 27: 395, 28: 583, 29: 583, 30: 583, 31: 583, 32: 583}

func settingsTabIndex(id string) int {
	for i, tab := range settingsTabs {
		if tab.id == id {
			return i
		}
	}
	return -1
}

// e2eSettingsSeedTurn sends "Say hi" as the main window would and waits
// for the reply and the server's turn-end rearview entry (as
// g6cSeedTurn does).
func e2eSettingsSeedTurn(t *testing.T, a *App, p *pump, tt *ui.Tester, base string) {
	p.until(t, "socket", 15*time.Second, tt, func() bool { return a.connected })
	a.send("Say hi")
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return a.current != "" })
	id := a.current
	p.until(t, "assistant reply", 30*time.Second, tt, func() bool {
		ts := a.states[id]
		if ts == nil || ts.data == nil || a.generating[id] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.TrimSpace(messageText(&m)) != "" {
				return true
			}
		}
		return false
	})
	client := api.NewClient(base)
	p.until(t, "rearview entry", 15*time.Second, tt, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s, err := client.RearviewStatus(ctx)
		return err == nil && s.Count >= 1
	})
	pageState[dataSState](&a.sw, "data").rvLoaded = false
}
