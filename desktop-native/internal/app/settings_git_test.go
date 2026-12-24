package app

import (
	"image/png"
	"os"
	"path/filepath"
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

// Failing CI goes back to the lead's thread unless the switch is turned off.
func TestSettingsGitLeadFixCI(t *testing.T) {
	fxWithLang(t, "en")
	a := New()
	a.settingsTree = map[string]any{"general": map[string]any{"language": "en"}}
	a.sw.tab, a.settingsTab = "git", "git"
	tt := ui.NewTester(a.SettingsView, 980, 740)
	tt.SetScale(2)
	frames := func() {
		for i := 0; i < 40; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	const title = "Send failing CI back to the thread"
	if !tt.HasText(title) {
		t.Fatalf("no switch in the Git page: %q", tt.Texts())
	}
	if dir := os.Getenv("ALMA_LEAD_SHOT_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "settings-git.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if !a.sw.on("git.leadFixCI") {
		t.Fatal("off when unset")
	}
	// The row's title comes first; the switch has it as its label.
	all := tt.FindAll(title)
	sw := all[len(all)-1]
	tt.ClickAt(sw.X+sw.W/2, sw.Y+sw.H/2)
	frames()
	if a.sw.on("git.leadFixCI") {
		t.Fatal("still on after a click")
	}
}
