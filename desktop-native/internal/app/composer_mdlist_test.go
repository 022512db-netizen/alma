package app

import (
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestCmpMarkdownListEnter(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		start     int
		end       int
		wantText  string
		wantCaret int
		wantOK    bool
	}{
		{
			name:      "ordered basic",
			text:      "1. first item",
			start:     13,
			end:       13,
			wantText:  "1. first item\n2. ",
			wantCaret: 17,
			wantOK:    true,
		},
		{
			name:      "ordered indented multi-digit",
			text:      "  9. ninth",
			start:     10,
			end:       10,
			wantText:  "  9. ninth\n  10. ",
			wantCaret: 17,
			wantOK:    true,
		},
		{
			name:      "ordered paren delimiter",
			text:      "1) alpha",
			start:     8,
			end:       8,
			wantText:  "1) alpha\n2) ",
			wantCaret: 12,
			wantOK:    true,
		},
		{
			name:      "ordered unicode caret in runes",
			text:      "1. 你好世界",
			start:     utf8.RuneCountInString("1. 你好世界"),
			end:       utf8.RuneCountInString("1. 你好世界"),
			wantText:  "1. 你好世界\n2. ",
			wantCaret: utf8.RuneCountInString("1. 你好世界\n2. "),
			wantOK:    true,
		},
		{
			name:      "ordered split mid-line",
			text:      "1. hello world",
			start:     8,
			end:       8,
			wantText:  "1. hello\n2.  world",
			wantCaret: 12,
			wantOK:    true,
		},
		{
			name:      "ordered empty item exits list",
			text:      "1. first\n2. ",
			start:     12,
			end:       12,
			wantText:  "1. first\n",
			wantCaret: 9,
			wantOK:    true,
		},
		{
			name:      "bullet dash",
			text:      "- first",
			start:     7,
			end:       7,
			wantText:  "- first\n- ",
			wantCaret: 10,
			wantOK:    true,
		},
		{
			name:      "bullet star indented",
			text:      "  * nested",
			start:     10,
			end:       10,
			wantText:  "  * nested\n  * ",
			wantCaret: 15,
			wantOK:    true,
		},
		{
			name:      "bullet plus",
			text:      "+ item",
			start:     6,
			end:       6,
			wantText:  "+ item\n+ ",
			wantCaret: 9,
			wantOK:    true,
		},
		{
			name:      "bullet empty exits list",
			text:      "- first\n- ",
			start:     10,
			end:       10,
			wantText:  "- first\n",
			wantCaret: 8,
			wantOK:    true,
		},
		{
			name:      "task unchecked continues unchecked",
			text:      "- [ ] todo",
			start:     10,
			end:       10,
			wantText:  "- [ ] todo\n- [ ] ",
			wantCaret: 17,
			wantOK:    true,
		},
		{
			name:      "task checked continues unchecked",
			text:      "- [x] done",
			start:     10,
			end:       10,
			wantText:  "- [x] done\n- [ ] ",
			wantCaret: 17,
			wantOK:    true,
		},
		{
			name:      "task empty exits list",
			text:      "- [ ] todo\n- [ ] ",
			start:     17,
			end:       17,
			wantText:  "- [ ] todo\n",
			wantCaret: 11,
			wantOK:    true,
		},
		{
			name:   "plain text ignored",
			text:   "hello world",
			start:  11,
			end:    11,
			wantOK: false,
		},
		{
			name:   "horizontal rule ignored",
			text:   "---",
			start:  3,
			end:    3,
			wantOK: false,
		},
		{
			name:   "no space after marker ignored",
			text:   "1.nope",
			start:  6,
			end:    6,
			wantOK: false,
		},
		{
			name:   "caret before marker ignored",
			text:   "1. item",
			start:  1,
			end:    1,
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, caret, ok := cmpMarkdownListEnter(tc.text, tc.start, tc.end)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (got %q)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got != tc.wantText || caret != tc.wantCaret {
				t.Fatalf("got (%q, %d), want (%q, %d)", got, caret, tc.wantText, tc.wantCaret)
			}
		})
	}
}

func TestComposerMarkdownListIntegration(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, _ := liveApp()
	a.cmpInit()
	a.cmp.models = []api.CmpModel{{ProviderID: "p", ProviderName: "P", ProviderType: "openai", ID: "m", Name: "M"}}
	a.defaultModel = "p:m"
	a.newChat()
	tt := ui.NewTester(a.View, 1100, 760)
	step := func() {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	step()
	step()

	// Default submitKey is Enter, so Shift+Enter continues lists.
	tt.Type("1. first")
	step()
	tt.Key(ui.Shift, ui.KeyEnter)
	step()
	if got := a.draft[""]; got != "1. first\n2. " {
		t.Fatalf("ordered Shift+Enter draft = %q, want %q", got, "1. first\n2. ")
	}
	tt.Type("second")
	step()
	if got := a.draft[""]; got != "1. first\n2. second" {
		t.Fatalf("after typing second: draft = %q", got)
	}
	// Another Shift+Enter makes "3. ", and Shift+Enter on empty "3. " exits the list.
	tt.Key(ui.Shift, ui.KeyEnter)
	step()
	if got := a.draft[""]; got != "1. first\n2. second\n3. " {
		t.Fatalf("ordered item 3 draft = %q", got)
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	step()
	if got := a.draft[""]; got != "1. first\n2. second\n" {
		t.Fatalf("empty marker exit draft = %q", got)
	}

	// Switch send key to Cmd+Enter so plain Enter continues unordered lists too.
	a.settingsTree = map[string]any{"keybindings": map[string]any{"sendMessage": "Cmd+Enter"}}
	a.draft[""] = ""
	step()
	tt.Type("- bullet one")
	step()
	tt.Key(0, ui.KeyEnter)
	step()
	if got := a.draft[""]; got != "- bullet one\n- " {
		t.Fatalf("bullet Enter (Cmd+Enter send mode) draft = %q, want %q", got, "- bullet one\n- ")
	}
	tt.Type("bullet two")
	step()
	if got := a.draft[""]; got != "- bullet one\n- bullet two" {
		t.Fatalf("after typing bullet two: draft = %q", got)
	}
}
