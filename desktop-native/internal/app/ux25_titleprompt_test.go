package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Settings → General → Tool Model folds "Title instructions" shut; opened,
// what is typed there lands in chat.titleInstructions, and a page with
// instructions already written opens with them showing.
func TestUx25TitleInstructions(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	a.sw.tab, a.settingsTab = "general", "general"
	tt := ui.NewTester(a.SettingsView, 980, 900)
	frames := func() {
		for i := 0; i < 40; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if tt.HasText("Resize") {
		t.Fatal("the box shows before the fold is opened")
	}
	if err := tt.Click("Title instructions"); err != nil {
		t.Fatalf("no Title instructions: %v; %q", err, tt.Texts())
	}
	frames()
	r, ok := tt.Find("Resize") // the box's grip
	if !ok {
		t.Fatalf("no box after opening: %q", tt.Texts())
	}
	tt.ClickAt(r.X-100, r.Y)
	frames()
	tt.Type("Short")
	frames()
	if got := a.sw.str(ux25TitlePath); got != "Short" {
		t.Fatalf("%s = %q", ux25TitlePath, got)
	}

	b := New()
	b.settingsTree = map[string]any{"chat": map[string]any{"titleInstructions": "Always English"}}
	b.sw.tab, b.settingsTab = "general", "general"
	tb := ui.NewTester(b.SettingsView, 980, 900)
	for i := 0; i < 40; i++ {
		tb.Advance(8 * time.Millisecond)
		tb.Frame()
	}
	if !tb.HasText("Resize") || b.sw.str(ux25TitlePath) != "Always English" {
		t.Fatalf("written instructions are folded away: %q", tb.Texts())
	}
}
