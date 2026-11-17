package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestT3Batch4Shots writes, light and dark, a sidebar title glimmering
// mid-sweep, a Keybindings row left Unassigned, and the Shell row of User
// Interface's Advanced fold (default, and a missing shell with its note)
// into $ALMA_T3B4_SHOTS (for design review); without it the test only
// draws them.
func TestT3Batch4Shots(t *testing.T) {
	dir := os.Getenv("ALMA_T3B4_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	run := func(tt *ui.Tester, n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	save := func(tt *ui.Tester, name string) {
		if dir == "" {
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	defer delete(m1Titles, "t2")
	for _, mode := range []string{"light", "dark"} {
		// The glimmer: the second thread's title regenerating.
		a, _ := liveApp()
		now := time.Now().UTC().Format(time.RFC3339)
		a.threads = append(a.threads,
			api.Thread{ID: "t2", Title: "Refactor the release pipeline", UpdatedAt: now},
			api.Thread{ID: "t3", Title: "Why does the dock icon bounce?", UpdatedAt: now})
		a.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		a.themeSetting = mode
		tt := ui.NewTester(a.View, 1100, 720)
		tt.SetScale(2)
		tt.SetDark(mode == "dark")
		tt.SetFocused(true)
		run(tt, 30)
		m1TitleGenerating("t2", true)
		// Mid-sweep: the band's middle a little left of the title's.
		for i := 0; i < 200; i++ {
			ph := float64(p3ClockSince(tt.Now())%int64(d1ShimmerPeriod)) / float64(d1ShimmerPeriod)
			if i > 10 && ph > 0.36 && ph < 0.40 {
				break
			}
			run(tt, 1)
		}
		if !glimmering("t2") {
			t.Fatalf("%s: t2 is not glimmering", mode)
		}
		save(tt, "glimmer-"+mode)
		delete(m1Titles, "t2")

		// Keybindings: Toggle Sidebar unassigned.
		sa := New()
		sa.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
		sa.themeSetting = mode
		sa.showSettings("keybindings", "")
		sa.kbSSet("toggleSidebar", "")
		st := ui.NewTester(sa.SettingsView, 980, 900)
		st.SetScale(2)
		st.SetDark(mode == "dark")
		run(st, 80)
		if !st.HasText("Unassigned") {
			t.Fatalf("%s: no Unassigned row: %q", mode, st.Texts())
		}
		save(st, "keybinding-unassigned-"+mode)

		// User Interface → Advanced → Shell.
		for _, missing := range []bool{false, true} {
			ua := New()
			ua.settingsTree = map[string]any{"general": map[string]any{"theme": mode}}
			ua.themeSetting = mode
			ua.showSettings("ui", "settings-ui-terminal-shell")
			if missing {
				ua.sw.set("terminal.shell", "/opt/homebrew/bin/fish-missing")
			}
			ut := ui.NewTester(ua.SettingsView, 980, 1000)
			ut.SetScale(2)
			ut.SetDark(mode == "dark")
			run(ut, 120)
			if _, ok := ut.Find("Shell"); !ok {
				t.Fatalf("%s: no Shell row: %q", mode, ut.Texts())
			}
			name := "terminal-shell-" + mode
			if missing {
				name = "terminal-shell-missing-" + mode
			}
			save(ut, name)
		}
		delete(sAdvOpen, "ui")
	}
}
