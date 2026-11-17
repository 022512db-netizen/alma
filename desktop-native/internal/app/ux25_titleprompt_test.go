package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Settings → General → Advanced holds "Title instructions"; what is typed
// there lands in chat.titleInstructions, and instructions already written
// show in the box.
func TestUx25TitleInstructions(t *testing.T) {
	sAdvOpen = map[string]bool{}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	prev := i18n.Language()
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	a := New()
	a.settingsTree = map[string]any{}
	a.sw.tab, a.settingsTab = "general", "general"
	tt := ui.NewTester(a.SettingsView, 980, 2400)
	frames := func(tt *ui.Tester) {
		for i := 0; i < 40; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(tt)
	if tt.HasText("Title instructions") {
		t.Fatal("Title instructions shows before Advanced is opened")
	}
	if err := tt.Click("Advanced"); err != nil {
		t.Fatalf("no Advanced: %v; %q", err, tt.Texts())
	}
	frames(tt)
	r, ok := tt.Find("Resize") // the box's grip
	if !ok || !tt.HasText("Title instructions") {
		t.Fatalf("no box after opening Advanced: %q", tt.Texts())
	}
	tt.ClickAt(r.X-100, r.Y)
	frames(tt)
	tt.Type("Short")
	frames(tt)
	if got := a.sw.str(ux25TitlePath); got != "Short" {
		t.Fatalf("%s = %q", ux25TitlePath, got)
	}

	b := New()
	b.settingsTree = map[string]any{"chat": map[string]any{"titleInstructions": "Always English"}}
	b.sw.tab, b.settingsTab = "general", "general"
	tb := ui.NewTester(b.SettingsView, 980, 2400)
	frames(tb) // the fold stays open for the rest of the run
	if !tb.HasText("Resize") || b.sw.str(ux25TitlePath) != "Always English" {
		t.Fatalf("written instructions do not show: %q", tb.Texts())
	}
}
