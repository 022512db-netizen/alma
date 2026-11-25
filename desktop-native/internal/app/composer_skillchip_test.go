package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestComposerSkillChipDelete: a <skill> chip in the composer goes whole
// with Backspace right after it (or after the space the slash picker put
// there) and with Delete right before it, wherever it sits in the text,
// and the caret stays where the chip was. A selection over it goes as any
// selection does. Before the fix the atomic delete wrote the editor but
// not the draft, so the next frame put the chip back and only the caret
// moved: to the start of the box for a chip at the start (Discord, Linux
// 0.4.1138).
func TestComposerSkillChipDelete(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		caret   int
		sel     int // runes selected right of the caret, with Shift+Right
		key     ui.Key
		want    string // the draft after the key, then "X" typed
		wantAll string
	}{
		{"start backspace after space", "<pdf> hello", 6, 0, ui.KeyBackspace, "hello", "Xhello"},
		{"start backspace after chip", "<pdf> hello", 5, 0, ui.KeyBackspace, " hello", "X hello"},
		{"start delete", "<pdf> hello", 0, 0, ui.KeyDelete, " hello", "X hello"},
		{"only chip backspace", "<pdf> ", 6, 0, ui.KeyBackspace, "", "X"},
		{"middle backspace", "hi <pdf> there", 9, 0, ui.KeyBackspace, "hi there", "hi Xthere"},
		{"middle delete", "hi <pdf> there", 3, 0, ui.KeyDelete, "hi  there", "hi X there"},
		{"end backspace", "hi <pdf>", 8, 0, ui.KeyBackspace, "hi ", "hi X"},
		{"end delete", "hi <pdf>", 3, 0, ui.KeyDelete, "hi ", "hi X"},
		{"selection over chip", "hi <pdf> there", 3, 6, ui.KeyBackspace, "hi there", "hi Xthere"},
		{"selection over start chip", "<pdf> hello", 0, 6, ui.KeyDelete, "hello", "Xhello"},
		{"plain backspace", "hi <pdf> there", 14, 0, ui.KeyBackspace, "hi <pdf> ther", "hi <pdf> therX"},
		{"unknown skill is text", "<nope> x", 6, 0, ui.KeyBackspace, "<nope x", "<nopeX x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
			a, _ := liveApp()
			a.defaultModel = "p:m"
			a.cmp.skillList = []api.SKSkill{{ID: "pdf", Name: "pdf", Enabled: true}}
			a.draft["t1"] = tc.text
			tt := ui.NewTester(a.View, 1200, 800)
			tt.Frame()
			a.cmp.caret, a.cmp.caretKey = tc.caret, "t1"
			tt.Frame()
			tt.Frame()
			for range tc.sel {
				tt.Key(ui.Shift, ui.KeyRight)
			}
			tt.Frame()
			tt.Key(0, tc.key)
			tt.Frame()
			tt.Frame()
			if got := a.draft["t1"]; got != tc.want {
				t.Fatalf("after %v: draft %q, want %q", tc.key, got, tc.want)
			}
			tt.Type("X")
			tt.Frame()
			if got := a.draft["t1"]; got != tc.wantAll {
				t.Fatalf("typed X: draft %q, want %q (caret not where the chip was?)", got, tc.wantAll)
			}
		})
	}
}
