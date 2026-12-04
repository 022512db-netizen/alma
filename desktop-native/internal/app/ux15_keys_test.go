package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// T3Code's keys: ⌘K toggles the palette, ⌘⇧[ / ⌘⇧] step through the
// threads, ⌘⇧M opens the model menu, and ⌘Z, away from text, takes back
// a delete while its toast offers Undo.
func TestUx15Keys(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second", UpdatedAt: now}, api.Thread{ID: "t3", Title: "Third", UpdatedAt: now})
	a.goneThreads = map[string]bool{}
	tt := ui.NewTester(a.View, 1100, 760)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()

	tt.Key(ui.Cmd, ui.KeyK)
	frames()
	if !a.pal.open {
		t.Fatal("⌘K did not open the palette")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	frames()
	if a.pal.open {
		t.Fatal("⌘K again did not close it")
	}

	from := a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	frames()
	if a.current == from {
		t.Fatal("⌘⇧] stayed on the thread")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	frames()
	if a.current != from {
		t.Fatalf("⌘⇧[ went to %q, want %q", a.current, from)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames()
	if !a.cmp.modelOpen {
		t.Fatal("⌘⇧M did not open the model menu")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	frames()
	if a.cmp.modelOpen {
		t.Fatal("⌘⇧M again did not close it")
	}

	tt.Key(ui.Cmd, ui.KeyU)
	frames()
	if !a.settingsOpen || a.settingsTab != "usage" {
		t.Fatalf("⌘U: settings open=%v tab=%q", a.settingsOpen, a.settingsTab)
	}
	a.settingsOpen = false

	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	frames()
	if ft := a.threadByID(a.current); ft == nil || !ft.IsFavorited {
		t.Fatal("⌘⇧P did not favorite the thread")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	frames()
	if a.threadByID(a.current).IsFavorited {
		t.Fatal("⌘⇧P again did not take it out")
	}

	a.settingsTree = map[string]any{"general": map[string]any{"theme": "light"}}
	a.themeSetting = "light"
	for _, want := range []string{"soft-dark", "dark", "system", "light"} {
		tt.Key(ui.Cmd|ui.Alt|ui.Shift, ui.KeyA)
		frames()
		if a.themeSetting != want {
			t.Fatalf("⌘⌥⇧A: theme %q, want %q", a.themeSetting, want)
		}
	}

	a.deleteThread("t3")
	frames()
	if a.threadByID("t3") != nil || !a.goneThreads["t3"] || a.ux15Undoable() == nil {
		t.Fatal("no pending delete")
	}
	if err := tt.Click("Hello"); err != nil { // away from the composer
		t.Fatal(err)
	}
	frames()
	tt.Key(ui.Cmd, ui.KeyZ)
	frames()
	if a.goneThreads["t3"] { // the list comes back from the server
		t.Fatal("⌘Z did not take the delete back")
	}
	if a.ux15Undoable() != nil {
		t.Fatal("the toast still offers Undo")
	}
}

// ⌥↑ in the composer, at its start, edits the last queued message.
func TestUx15EditQueued(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	a.handleEvent(ev("message_added", mustMsg("m1", "user", "hello", 0)))
	tt := ui.NewTester(a.View, 1100, 760)
	a.cmp.queue[id] = []*cmpQueued{{id: "q1", content: "first"}, {id: "q2", content: "second"}}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	// The composer has the focus as the thread opens, its caret at the start.
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if a.cmp.editID != "q2" || a.cmp.editText != "second" {
		t.Fatalf("⌥↑: editing %q %q", a.cmp.editID, a.cmp.editText)
	}
	tt.Frame()
	tt.Type("!") // into the row's field
	tt.Frame()
	if a.cmp.editText != "second!" || a.draft[id] != "" {
		t.Fatalf("typed into the edit %q, the draft %q", a.cmp.editText, a.draft[id])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.cmp.editID != "" {
		t.Fatal("Escape kept the edit")
	}
	// Away from the start, the key is the text's.
	if err := tt.Click("hello"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("hi") // goes to the composer (ux13_typefocus.go)
	tt.Frame()
	if a.draft[id] != "hi" {
		t.Fatalf("draft %q", a.draft[id])
	}
	tt.Key(ui.Alt, ui.KeyUp)
	tt.Frame()
	if a.cmp.editID != "" {
		t.Fatal("⌥↑ away from the start edited a queued message")
	}
}

// ⌘⇧E steps the reasoning effort, Off after the highest, and shows it.
func TestUx15StepEffort(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir()) // the composer's prefs
	t.Cleanup(cmpPrefsW.wg.Wait)           // the prefs land before the folder goes
	a, _ := liveApp()
	a.cmpInit()
	a.cmp.models = []api.CmpModel{{ProviderID: "p", ID: "m", Capabilities: api.CmpCaps{Reasoning: true, ReasoningLevels: []string{"low", "high"}}}}
	a.defaultModel = "p:m"
	a.states["t1"].data.Model = "p:m"
	m := a.cmpModel("p:m")
	a.cmp.effort["t1"] = "low"
	var seen []string
	for i := 0; i < 3; i++ {
		a.ux15StepEffort()
		seen = append(seen, a.cmpEffort("t1", m))
	}
	if got := strings.Join(seen, ","); got != "high,off,low" {
		t.Fatalf("steps = %s", got)
	}
	if !a.cmp.effortP.open {
		t.Fatal("the card did not show")
	}
	a.generating["t1"] = true
	a.ux15StepEffort()
	if a.cmpEffort("t1", m) != "low" {
		t.Fatal("stepped while a reply streams")
	}
}

// ⌘↩ while a reply runs sends the box into it, unless ⌘↩ is the send key.
func TestUx15SteerKey(t *testing.T) {
	a, _ := liveApp()
	a.cmpInit()
	k := ui.TextKey{Key: ui.KeyEnter, Mods: ui.Cmd}
	if a.ux15SteerKey("t1", k, "Enter") {
		t.Fatal("steered with no reply running")
	}
	a.generating["t1"] = true
	if !a.ux15SteerKey("t1", k, "Enter") {
		t.Fatal("⌘↩ did not steer")
	}
	if a.ux15SteerKey("t1", k, kbSFormat(ui.Cmd, ui.KeyEnter)) {
		t.Fatal("steered when ⌘↩ is the send key")
	}
	if a.ux15SteerKey("t1", ui.TextKey{Key: ui.KeyEnter}, "Enter") || a.ux15SteerKey("", k, "Enter") {
		t.Fatal("steered on plain Enter or with no thread")
	}
	var during bool
	if !a.ux15SteerSubmit(func(string) bool { during = a.cmp.steerOnce; return true }, "x") || !during {
		t.Fatal("submit did not see the steer")
	}
	if a.cmp.steerOnce {
		t.Fatal("steerOnce stayed set")
	}
}

// ⌘⌥↩ sends and leaves the thread for a new chat; from a new chat it
// starts the thread without opening it.
func TestUx15BackgroundSend(t *testing.T) {
	a, _ := liveApp()
	a.cmpInit()
	if !a.ux15BackgroundKey(ui.TextKey{Key: ui.KeyEnter, Mods: ui.Cmd | ui.Alt}, "Enter") ||
		a.ux15BackgroundKey(ui.TextKey{Key: ui.KeyEnter, Mods: ui.Cmd | ui.Alt}, kbSFormat(ui.Cmd|ui.Alt, ui.KeyEnter)) ||
		a.ux15BackgroundKey(ui.TextKey{Key: ui.KeyEnter, Mods: ui.Cmd}, "Enter") {
		t.Fatal("ux15BackgroundKey")
	}
	a.current = "t1"
	if a.ux15BackgroundSubmit("t1", func(string) bool { return false }, "x") || a.current != "t1" {
		t.Fatal("left the thread though nothing was sent")
	}
	var bg bool
	a.draft["t1"] = "x"
	if !a.ux15BackgroundSubmit("t1", func(string) bool { bg = a.cmp.bgOnce; return true }, "x") {
		t.Fatal("not sent")
	}
	if bg || a.current != "" || a.draft["t1"] != "" {
		t.Fatalf("from a thread: bg=%v current=%q draft=%q", bg, a.current, a.draft["t1"])
	}
	if !a.ux15BackgroundSubmit("", func(string) bool { bg = a.cmp.bgOnce; return true }, "x") || !bg || a.cmp.bgOnce {
		t.Fatalf("from a new chat: bg=%v after=%v", bg, a.cmp.bgOnce)
	}
}
