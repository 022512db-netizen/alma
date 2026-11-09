package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestComposerSendKey: every keybindings.sendMessage the Keybindings page
// records sends from the focused composer, and only that chord does: the
// others break the line or do nothing. A Cmd+Enter or Ctrl+Enter binding
// used to be registered as a window shortcut too, which claimed the key
// ahead of the text area, so it never sent.
func TestComposerSendKey(t *testing.T) {
	type chord struct {
		mods ui.Modifiers
		name string
	}
	chords := []chord{{0, "Enter"}, {ui.Shift, "Shift+Enter"}, {ui.Super, "Cmd+Enter"}, {ui.Ctrl, "Ctrl+Enter"}, {ui.Alt, "Alt+Enter"}}
	for _, setting := range []string{"", "Enter", "Shift+Enter", "Cmd+Enter", "Ctrl+Enter", "Alt+Enter", "Cmd+Shift+Enter"} {
		want := setting
		if want == "" {
			want = "Enter" // unset or cleared: the default
		}
		for _, k := range append(chords, chord{ui.Super | ui.Shift, "Cmd+Shift+Enter"}) {
			a, _ := liveApp()
			a.defaultModel = "p:m"
			kb := map[string]any{}
			if setting != "" {
				kb["sendMessage"] = setting
			}
			a.settingsTree = map[string]any{"keybindings": kb}
			tt := ui.NewTester(a.View, 1200, 800)
			tt.Frame()
			tt.Frame()
			tt.Type("hello")
			tt.Frame()
			if got := a.draft[a.current]; got != "hello" {
				t.Fatalf("%q: typed draft %q", setting, got)
			}
			tt.Key(k.mods, ui.KeyEnter)
			tt.Frame()
			// Not connected, a submit says so in a toast and keeps the text.
			sent := false
			for _, it := range a.toasts {
				sent = sent || it.title == "Not connected to the Alma server yet"
			}
			if sent != (k.name == want) {
				t.Errorf("binding %q, pressed %s: sent %v, want %v (draft %q)", setting, k.name, sent, k.name == want, a.draft[a.current])
			}
		}
	}
}

// TestComposerSendKeyPrimary: the platform's primary modifier (Cmd on
// macOS, Ctrl elsewhere) as the Keybindings page records it sends.
func TestComposerSendKeyPrimary(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	a.settingsTree = map[string]any{"keybindings": map[string]any{"sendMessage": kbSFormat(ui.Cmd, ui.KeyEnter)}}
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	tt.Frame()
	tt.Type("hello")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.toasts) != 0 || a.draft[a.current] != "hello\n" {
		t.Fatalf("plain Enter: toasts %d, draft %q (want a line break)", len(a.toasts), a.draft[a.current])
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if len(a.toasts) != 1 || a.toasts[0].title != "Not connected to the Alma server yet" {
		t.Fatalf("%s did not submit: %d toasts", kbSFormat(ui.Cmd, ui.KeyEnter), len(a.toasts))
	}
}
