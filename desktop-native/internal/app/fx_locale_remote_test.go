package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Language picked on another computer's settings page: this window's
// words change and the choice is saved as this computer's, not that
// computer's (Discord: HuanCheng Bai).
func TestSetUILanguageOnRemotePageIsThisComputers(t *testing.T) {
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	r := &App{}
	r.settingsTree = map[string]any{"general": map[string]any{"language": "en", "theme": "dark"}}
	r.sw.saved = map[string]any{"general": map[string]any{"language": "en", "theme": "dark"}}
	r.sw.local = map[string]any{"general": map[string]any{"language": "en", "theme": "dark"}}
	k := &App{}
	k.rc.parent = r
	r.rc.kids = map[string]*App{"devbox": k}

	k.setUILanguage("zh")
	if got := i18n.Language(); got != "zh" {
		t.Fatalf("window language %q, want zh", got)
	}
	g, _ := r.settingsTree["general"].(map[string]any)
	if g["language"] != "zh" || g["theme"] != "dark" {
		t.Errorf("this computer's general = %v", g)
	}
	if r.sw.dirty() {
		t.Errorf("this computer's settings window left dirty: local %v saved %v", r.sw.local, r.sw.saved)
	}
	if k.sw.local != nil {
		t.Errorf("written to the other computer's settings: %v", k.sw.local)
	}
	// The language this computer's settings load with keeps it.
	fxApplyLanguage([]byte(`{"language":"zh"}`))
	if i18n.Language() != "zh" {
		t.Error("reload went back")
	}

	// On this computer's own page: its draft, saved by the page.
	r.setUILanguage("ja")
	if i18n.Language() != "ja" || r.sw.local["general"].(map[string]any)["language"] != "ja" {
		t.Errorf("own page: %q %v", i18n.Language(), r.sw.local)
	}
}
