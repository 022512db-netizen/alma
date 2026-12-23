package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A click on an environment's name in the key button's menu moves the tab
// there, the menu ticks the tab's own, "Default" leads back, and "+" stays
// in the environment of the tab in front (Discord: qiuyu).
func TestBpEnvPick(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	fxWithLang(t, "en")
	a, _ := liveApp()
	if a.settingsTree == nil {
		a.settingsTree = map[string]any{}
	}
	a.settingsTree["browser"] = map[string]any{"environments": []any{
		map[string]any{"id": "env-work", "name": "Work", "color": "#22a55b"},
	}}
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 6; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	frames()
	b := a.bpS()
	w := a.bpWorkspace("w1")
	env := func() string { return w.activeTab().envID }
	pick := func(name string) {
		t.Helper()
		b.cookieOpen = true
		frames()
		if os.Getenv("BP_ENV_SHOT") != "" {
			t.Setenv("REASONING_SHOTS", os.Getenv("BP_ENV_SHOT"))
			rfSave(t, tt, "env-"+strings.ToLower(name))
		}
		// The ticked row keeps the menu's light ground: no accent under it.
		if cur, ok := tt.Find("Default"); ok && env() == "" {
			r, g, bl, _ := tt.Image().At(int(cur.X+cur.W/2), int(cur.Y+2)).RGBA()
			if r>>8 < 200 || g>>8 < 200 || bl>>8 < 200 {
				t.Fatalf("the ticked row is dark: %d %d %d", r>>8, g>>8, bl>>8)
			}
		}
		if err := tt.Click(name); err != nil {
			t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
		}
		frames()
		if b.cookieOpen {
			t.Fatalf("picking %s left the menu open", name)
		}
	}

	// A blank tab changes in place.
	n := len(w.tabs)
	pick("Work")
	if env() != "env-work" || len(w.tabs) != n {
		t.Fatalf("Work: env %q, tabs %d, want env-work in the same %d", env(), len(w.tabs), n)
	}
	// "+" stays there.
	plus := tt.FindAll("New tab") // the blank tab's title says the same
	if len(plus) == 0 {
		t.Fatalf("no + button; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	r := plus[0]
	for _, m := range plus {
		if m.Y < 60 && m.X > r.X {
			r = m
		}
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames()
	if env() != "env-work" || len(w.tabs) != n+1 {
		t.Fatalf("+: env %q, tabs %d; clicked %v of %v", env(), len(w.tabs), r, plus)
	}
	// A page opens again beside itself, and the old tab keeps its sign-in.
	page := w.activeTab()
	page.url = "https://example.com/"
	frames()
	pick("Default")
	if at := w.activeTab(); at == page || at.envID != "" || at.url != page.url || page.envID != "env-work" {
		t.Fatalf("Default: tab %+v, page env %q", at, page.envID)
	}
	// The tab's own environment is only ticked: a click changes nothing.
	n = len(w.tabs)
	pick("Default")
	if env() != "" || len(w.tabs) != n {
		t.Fatalf("Default again: env %q, tabs %d, want %d", env(), len(w.tabs), n)
	}
}
