package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The tray menu follows the UI language (Discord: tangcuyu, Linux).
func TestMenusTrayItemsTranslated(t *testing.T) {
	prev := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	want := map[string][]string{
		"en": {"Show Alma", "Quick Chat", "", "Activity Recorder", "", "Settings", "", "Quit Alma"},
		"zh": {"显示 Alma", "快速对话", "", "活动记录器", "", "设置", "", "退出 Alma"},
		"ja": {"Alma を表示", "クイックチャット", "", "アクティビティレコーダー", "", "設定", "", "Alma を終了"},
	}
	for lang, labels := range want {
		i18n.SetLanguage(lang)
		a := New()
		items := a.menusTrayItems(i18n.T("tray.activityRecorder", ""), i18n.T("tray.startRecording", ""))
		if len(items) != len(labels) {
			t.Fatalf("%s: %d items, want %d", lang, len(items), len(labels))
		}
		for i, it := range items {
			if it.Label != labels[i] {
				t.Errorf("%s: item %d = %q, want %q", lang, i, it.Label, labels[i])
			}
		}
		for _, sub := range items[3].Submenu {
			if lang != "en" && (sub.Label == "Start recording" || sub.Label == "Show recent activity digest" || sub.Label == "Open recorder settings…") {
				t.Errorf("%s: submenu still English: %q", lang, sub.Label)
			}
		}
	}
}

// Windows defaults to the two-tone portrait (readable on dark and light
// taskbars without inverting the face into a white silhouette, Discord: Smb),
// with an explicit opt-in to the monochrome template.
func TestMenusTrayIconSelection(t *testing.T) {
	cases := []struct {
		goos, style string
		wantData    []byte
		wantTmpl    bool
	}{
		{"darwin", "", menusTrayTemplate, true},
		{"darwin", trayIconStyleOriginal, menusTrayTemplate, true},
		{"linux", "", menusTrayColor, false},
		{"linux", trayIconStyleMonochrome, menusTrayColor, false},
		{"windows", "", menusTrayColor, false},
		{"windows", trayIconStyleOriginal, menusTrayColor, false},
		{"windows", "unknown", menusTrayColor, false},
		{"windows", trayIconStyleMonochrome, menusTrayTemplate, true},
	}
	for _, tc := range cases {
		got, tmpl := menusTrayIcon(tc.goos, tc.style)
		if tmpl != tc.wantTmpl || len(got) != len(tc.wantData) {
			t.Errorf("menusTrayIcon(%q, %q) = (len=%d, tmpl=%v), want (len=%d, tmpl=%v)",
				tc.goos, tc.style, len(got), tmpl, len(tc.wantData), tc.wantTmpl)
		}
	}
}
