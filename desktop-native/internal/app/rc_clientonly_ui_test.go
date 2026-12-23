package app

import "testing"

// A computer that is only a client runs no backend, so its settings are
// the row read at launch: another computer's chat there keeps this
// computer's text size, fonts and colors (Discord: Kayphoon).
func TestRcClientOnlyKeepsThisComputersInterface(t *testing.T) {
	r := New()
	r.Gd1LaunchTheme(`{"general":{"theme":"dark"},"themeConfig":{"darkTheme":"nord"},"ui":{"fontSize":16,"fontFamily":"Avenir","projectRecentLimit":9,"toolCardDefaultExpand":"never"}}`)
	k := New()
	k.rc.parent, k.rc.host = r, "h1"
	k.rcSync()
	for name, a := range map[string]*App{"this computer": r, "the remote chat": k} {
		if v, _ := a.uiSSetting("fontSize").(float64); v != 16 {
			t.Errorf("%s: fontSize %v, want 16", name, a.uiSSetting("fontSize"))
		}
		if v, _ := a.settingAt("ui.fontFamily").(string); v != "Avenir" {
			t.Errorf("%s: fontFamily %q", name, v)
		}
		if n := a.sbRecentN(); n != 9 {
			t.Errorf("%s: %d recent chats, want 9", name, n)
		}
		if m := a.ux25ToolExpandMode(); m != "never" {
			t.Errorf("%s: tool cards %q", name, m)
		}
		if pal, _ := a.tcPalette(true); pal == nil {
			t.Errorf("%s: no color theme", name)
		}
	}
	// The backend's settings take over, their absent keys too.
	r.settingsTree = map[string]any{"ui": map[string]any{"fontSize": float64(14)}}
	k.rcSync()
	for name, a := range map[string]*App{"this computer": r, "the remote chat": k} {
		if v, _ := a.settingAt("ui.fontSize").(float64); v != 14 {
			t.Errorf("%s: fontSize %v after the backend's settings, want 14", name, v)
		}
		if v, _ := a.uiSSetting("fontFamily").(string); v != "" {
			t.Errorf("%s: the launch font %q outlived the backend's settings", name, v)
		}
	}
}
