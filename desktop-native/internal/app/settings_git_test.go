package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Settings → Git shows the commit message language, English when unset,
// and a pick lands in git.commitMessageLanguage of the draft.
func TestSettingsGitCommitLanguage(t *testing.T) {
	fxWithLang(t, "en") // restored after: a leaked language breaks later tests
	a := New()
	a.settingsTree = map[string]any{"general": map[string]any{"language": "zh"}}
	a.sw.tab, a.settingsTab = "git", "git"
	tt := ui.NewTester(a.SettingsView, 980, 740)
	frames := func() {
		for i := 0; i < 40; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if _, ok := tt.Find("English"); !ok {
		t.Fatalf("no English in the Git page: %q", tt.Texts())
	}
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	frames()
	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("no 简体中文 option: %v; %q", err, tt.Texts())
	}
	frames()
	if got := a.sw.str("git.commitMessageLanguage"); got != "zh" {
		t.Fatalf("git.commitMessageLanguage = %q", got)
	}
}
