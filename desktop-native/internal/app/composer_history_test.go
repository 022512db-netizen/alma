package app

import (
	"fmt"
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
	if items := h.items("b"); len(items) != 2 {
		t.Fatalf("items = %q", items)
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

	// Each box has its own history (X: a chat's Up brought back what was
	// sent in another chat), and it persists.
	if _, ok := h.Step("other", ui.KeyUp, 0, "", 0, 0); ok {
		t.Fatal("Up in another box brought back b's messages")
	}
	h.Add("other", "elsewhere")
	if s, ok := h.Step("other", ui.KeyUp, 0, "", 0, 0); !ok || s != "elsewhere" {
		t.Fatalf("other box Up = %q %v", s, ok)
	}
	if s, ok := h.Step("other", ui.KeyUp, 0, "elsewhere", 0, 0); !ok || s != "elsewhere" {
		t.Fatalf("other box second Up = %q %v (only its own message)", s, ok)
	}
	if s, ok := h.Step("b", ui.KeyUp, 0, "", 0, 0); !ok || s != "two\nlines" {
		t.Fatalf("b Up after other's send = %q %v", s, ok)
	}
	var saved []*inputHistoryBox
	if !artPrefGet("test.history", &saved) || len(saved) != 2 || saved[0].Box != "b" || len(saved[0].Items) != 2 || saved[1].Box != "other" {
		t.Fatalf("saved = %+v", saved)
	}
	h2 := &inputHistory{pref: "test.history"}
	if got := h2.items("b"); len(got) != 2 || got[1] != "two\nlines" {
		t.Fatalf("reloaded b = %q", got)
	}

	// A new chat's box hands its first message to the thread it made.
	h.Add("", "hello new chat")
	h.Rename("", "t1")
	if got := h.items(""); len(got) != 0 {
		t.Fatalf("new chat box kept %q", got)
	}
	if s, ok := h.Step("t1", ui.KeyUp, 0, "", 0, 0); !ok || s != "hello new chat" {
		t.Fatalf("t1 Up = %q %v", s, ok)
	}

	// Only the boxes written to last are kept, each with its last messages.
	for i := 0; i < inputHistoryBoxes+5; i++ {
		h.Add(fmt.Sprint("box", i), "x")
	}
	if len(h.boxes) != inputHistoryBoxes || h.items("b") != nil || h.items(fmt.Sprint("box", inputHistoryBoxes+4)) == nil {
		t.Fatalf("%d boxes kept", len(h.boxes))
	}
	for i := 0; i < inputHistoryMax+10; i++ {
		h.Add("long", fmt.Sprint(i))
	}
	if got := h.items("long"); len(got) != inputHistoryMax || got[len(got)-1] != fmt.Sprint(inputHistoryMax+9) {
		t.Fatalf("long box keeps %d", len(got))
	}
}

// TestComposerHistoryKeys: in the Alma composer, Up on the empty box puts
// the last message sent back, with the caret at its end; Down empties it;
// Up in a draft leaves the draft alone.
func TestComposerHistoryKeys(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	old := cmpHistory
	cmpHistory = &inputHistory{pref: "composer.history.byChat", loaded: true}
	defer func() { cmpHistory = old }()
	a, _ := liveApp()
	a.defaultModel = "p:m"
	// Another chat's messages never come up here.
	cmpHistory.boxes = []*inputHistoryBox{{Box: a.current, Items: []string{"first", "second"}}, {Box: a.current + "-other", Items: []string{"another chat"}}}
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
	step(ui.KeyUp, "first") // the chat's oldest: no other chat's after it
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
	hdcHistory = &inputHistory{pref: "herdr.composer.history.byPane", loaded: true,
		boxes: []*inputHistoryBox{{Box: "h:p1", Items: []string{"ls", "git status"}}, {Box: "h:p2", Items: []string{"rm -rf build"}}}}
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
	step(ui.KeyUp, "ls") // the pane's oldest: another pane's are not here
	step(ui.KeyDown, "git status")
	tt.Type("x")
	tt.Frame()
	if d.text != "git statusx" {
		t.Fatalf("typed after recall: %q", d.text)
	}
	step(ui.KeyUp, "git statusx")
}
