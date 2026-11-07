//go:build e2e

package app

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// g6Ctx is what a tab's extra shots get: the tester, the app and a
// settle that pumps posted work and frames for d.
type g6Ctx struct {
	t      *testing.T
	tt     *ui.Tester
	a      *App
	base   string
	settle func(d time.Duration)
	shot   func(name string)
}

// g6Extras holds per-tab extra shots (dialogs, menus, hover), registered
// from each tab's e2e file: func init() { g6Extras["data"] = ... }.
var g6Extras = map[string]func(x *g6Ctx){}

// g6NavScroll is how far the Electron reference's section list is
// scrolled in light-s-NN (Playwright scrolls each clicked nav row into
// view), by tab index.
var g6NavScroll = map[int]float32{17: 20, 18: 367, 19: 367, 20: 367, 21: 367, 22: 367, 23: 367, 24: 367, 25: 367, 26: 367, 27: 395, 28: 620, 29: 620, 30: 620, 31: 620, 32: 620, 33: 620} // refs shot at origin 797048a0 (wt/r4-out/ref-main)

// TestE2ESettingsG6 shoots the tabs in ALMA_E2E_TABS as the references
// are shot: the nav scrolled as Playwright left it and the window dirty
// (an earlier tab marks it in the Electron run), then each tab's extras.
func TestE2ESettingsG6(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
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
		return a.settingsTree != nil && len(a.models) > 0
	})
	settle := func(d time.Duration) {
		// Both clocks: the server answers in wall time, animations run on
		// the tester's; a slow (blurred) frame must not cut an animation.
		end := time.Now().Add(d)
		for v := time.Duration(0); v < d || time.Now().Before(end); v += 8 * time.Millisecond {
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
	settle(800 * time.Millisecond)
	x := &g6Ctx{t: t, tt: tt, a: a, base: base, settle: settle, shot: func(n string) { shot(t, tt, n) }}
	scrolled := float32(0)
	for _, id := range strings.Split(os.Getenv("ALMA_E2E_TABS"), ",") {
		idx := -1
		for i, tab := range settingsTabs {
			if tab.id == id {
				idx = i
			}
		}
		if idx < 0 {
			continue
		}
		a.sw.tab = id
		a.settingsTab = id
		// Dirty, as the reference window is by this point.
		a.sw.set("__e2eDirty", true)
		if d := g6NavScroll[idx] - scrolled; d != 0 {
			tt.Scroll(100, 400, 0, d)
			scrolled += d
		}
		tt.Move(1, 1) // off every control: no hover in the shot
		settle(1200 * time.Millisecond)
		x.shot(fmt.Sprintf("s-%02d", idx))
		if fn := g6Extras[id]; fn != nil {
			fn(x)
		}
	}
}
