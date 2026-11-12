package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestInputHistoryStep(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	h := &inputHistory{pref: "test.history"}
	up := func(text string, caret int) (string, bool) {
		return h.Step("b", ui.KeyUp, 0, text, caret, caret)
	}
	down := func(text string, caret int) (string, bool) {
		return h.Step("b", ui.KeyDown, 0, text, caret, caret)
	}

	if _, ok := up("", 0); ok {
		t.Fatal("Up with no history took the key")
	}
	h.Add("b", "one")
	h.Add("b", "two\nlines")
	h.Add("b", "two\nlines") // a repeat is kept once
	h.Add("b", "  ")         // blank is not kept
	if len(h.items) != 2 {
		t.Fatalf("items = %q", h.items)
	}

	s, ok := up("", 0)
	if !ok || s != "two\nlines" {
		t.Fatalf("Up on empty = %q %v", s, ok)
	}
	// The caret on the second line: Up moves it, not the history.
	if _, ok := up(s, len([]rune(s))); ok {
		t.Fatal("Up off the first line took the key")
	}
	s, ok = up(s, 2)
	if !ok || s != "one" {
		t.Fatalf("second Up = %q %v", s, ok)
	}
	if s2, ok := up(s, 0); !ok || s2 != "one" {
		t.Fatalf("Up at the oldest = %q %v", s2, ok)
	}
	s, ok = down(s, 3)
	if !ok || s != "two\nlines" {
		t.Fatalf("Down = %q %v", s, ok)
	}
	if _, ok := down(s, 0); ok {
		t.Fatal("Down off the last line took the key")
	}
	s, ok = down(s, len([]rune(s)))
	if !ok || s != "" {
		t.Fatalf("Down past the newest = %q %v", s, ok)
	}
	if _, ok := down("", 0); ok {
		t.Fatal("Down on empty, not browsing, took the key")
	}

	// Text being written keeps its arrows, and so does a recalled one once edited.
	if _, ok := up("draft", 5); ok {
		t.Fatal("Up in a draft took the key")
	}
	s, _ = up("", 0)
	if _, ok := up(s+"!", 0); ok {
		t.Fatal("Up in an edited recall took the key")
	}
	if _, ok := h.Step("b", ui.KeyUp, ui.Shift, "", 0, 0); ok {
		t.Fatal("Shift+Up took the key")
	}

	// Boxes browse apart, and history persists.
	if s, ok := h.Step("other", ui.KeyUp, 0, "", 0, 0); !ok || s != "two\nlines" {
		t.Fatalf("other box Up = %q %v", s, ok)
	}
	var saved []string
	if !artPrefGet("test.history", &saved) || len(saved) != 2 {
		t.Fatalf("saved = %q", saved)
	}
}

// TestComposerHistoryKeys: in the Alma composer, Up on the empty box puts
// the last message sent back, with the caret at its end; Down empties it;
// Up in a draft leaves the draft alone.
func TestComposerHistoryKeys(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cmpHistory
	cmpHistory = &inputHistory{pref: "composer.history", loaded: true, items: []string{"first", "second"}}
	defer func() { cmpHistory = old }()
	a, _ := liveApp()
	a.defaultModel = "p:m"
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	tt.Frame()
	step := func(k ui.Key, want string) {
		t.Helper()
		tt.Key(0, k)
		tt.Frame()
		if got := a.draft[a.current]; got != want {
			t.Fatalf("after %v: draft %q, want %q", k, got, want)
		}
	}
	step(ui.KeyUp, "second")
	step(ui.KeyUp, "first")
	step(ui.KeyDown, "second")
	tt.Type("!")
	tt.Frame()
	if got := a.draft[a.current]; got != "second!" {
		t.Fatalf("typed after recall: %q (caret not at the end?)", got)
	}
	step(ui.KeyUp, "second!") // edited: the arrow is the editor's
	tt.Key(ui.Super, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	step(ui.KeyUp, "second")
	step(ui.KeyDown, "")
}

// TestHerdrComposerHistoryKeys: the same in the herdr chat's composer.
func TestHerdrComposerHistoryKeys(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := hdcHistory
	hdcHistory = &inputHistory{pref: "herdr.composer.history", loaded: true, items: []string{"ls", "git status"}}
	defer func() { hdcHistory = old }()
	a := New()
	p := theme.Light()
	s := &hdcState{panes: map[string]*hdcPaneSt{}, drafts: map[string]*hdcDraft{}}
	ps := &hdcPaneSt{key: "h:p1", sel: &hdcSel{Pane: herdr.ChatPane{ID: "p1"}}, focusComposer: true}
	tt := ui.NewTester(func(c *ui.Context) {
		a.hdcComposer(c, p, s, ps, herdr.ChatState{}, func() {})
	}, 600, 300)
	tt.Frame()
	tt.Frame()
	d := s.draft(ps.key)
	step := func(k ui.Key, want string) {
		t.Helper()
		tt.Key(0, k)
		tt.Frame()
		if d.text != want {
			t.Fatalf("after %v: text %q, want %q", k, d.text, want)
		}
	}
	step(ui.KeyUp, "git status")
	step(ui.KeyUp, "ls")
	step(ui.KeyDown, "git status")
	tt.Type("x")
	tt.Frame()
	if d.text != "git statusx" {
		t.Fatalf("typed after recall: %q", d.text)
	}
	step(ui.KeyUp, "git statusx")
}
