package app

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Settings → Projects → "Auto Worktree for all projects" is one switch for
// every project (Discord), read back at once by the composer.
func TestAutoWorktreeAllSetting(t *testing.T) {
	a := &App{}
	a.sw.begin(map[string]any{})
	if a.wsAutoWorktreeAll() {
		t.Fatal("on by default")
	}
	a.wsSaveGeneral("autoWorktreeAll", true)
	if !a.wsAutoWorktreeAll() {
		t.Fatal("switching it on did not reach the settings tree")
	}
	if !a.sw.on("general.autoWorktreeAll") {
		t.Fatal("the settings window's copy missed it")
	}
	a.wsSaveGeneral("autoWorktreeAll", false)
	if a.wsAutoWorktreeAll() {
		t.Fatal("switching it off did not stick")
	}
	a.wsSetDefault("ws1")
	if a.wsAutoWorktreeAll() || a.settingAt("general.defaultWorkspaceId") != "ws1" {
		t.Fatal("setting the default project lost a general key")
	}
	a.wsSetDefault("")
	if a.settingAt("general.defaultWorkspaceId") != nil {
		t.Fatal("clearing the default project left it set")
	}
}

// TestAutoWorktreeAllShot draws Settings → Projects with the switch on, into
// $ALMA_WS_SHOTS (for design review); without it the test only draws it.
func TestAutoWorktreeAllShot(t *testing.T) {
	dir := os.Getenv("ALMA_WS_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)
	for _, all := range []bool{false, true} {
		a := New()
		a.settingsTree = map[string]any{"general": map[string]any{"autoWorktreeAll": all}}
		a.sw.tab = "workspace"
		st := pageState[wsState](&a.sw, "workspace")
		st.asked = true
		st.list = []api.WSWorkspace{
			{ID: "w1", Name: "alma", Path: "/Users/me/code/alma"},
			{ID: "w2", Name: "notes", Path: "/Users/me/notes", AutoWorktree: true},
		}
		st.git = map[string]bool{"w1": true, "w2": true}
		tt := ui.NewTester(a.SettingsView, 980, 600)
		tt.SetScale(2)
		for i := 0; i < 40; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("ws-all-%v.png", all)), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
