package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// X: @AnderLu29 — the permissions step says the Activity Recorder records
// the screen and uses the chat model in the background, with its switch
// off unless the user turned it on; switching stores the choice.
func TestPjRecorderRowOptIn(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{"dismissed": true})
	a.cvOnboardingGate()
	s := &a.pj().perm
	if !s.shown || s.recOn {
		t.Fatalf("shown %v recOn %v: want the step, recorder off", s.shown, s.recOn)
	}
	prev := i18n.Language()
	defer i18n.SetLanguage(prev)
	for _, lang := range []string{"zh", "ja", "en"} {
		i18n.SetLanguage(lang)
		if i18n.T("settings.permissions.activityRecorderHint", "") == "" {
			t.Fatalf("%s: no hint string", lang)
		}
	}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(520).Padding(24).Children(func() {
			a.permChecklist(c, p, &permState{data: &permPlatform{platform: "darwin", supported: true, items: []permItem{
				{key: "screenRecording", granted: true, required: true},
			}}}, &permMount{})
			a.pjRecorderRow(c, p, s)
		})
	}, 560, 320)
	tt.Frame()
	if _, ok := tt.Find(i18n.T("settings.permissions.activityRecorderHint", "")); !ok {
		t.Fatalf("hint not drawn: %q", tt.Texts())
	}
	if dir := os.Getenv("ALMA_PJREC_SHOTS"); dir != "" {
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "pj-recorder-off.png"), buf.Bytes(), 0o644)
		}
	}
	a.pjSetRecorder(s, true)
	ar, _ := a.settingsTree["activityRecorder"].(map[string]any)
	if !s.recOn || ar["enabled"] != true {
		t.Fatalf("on: recOn %v settings %v", s.recOn, ar)
	}
	a.pjSetRecorder(s, false)
	ar, _ = a.settingsTree["activityRecorder"].(map[string]any)
	if s.recOn || ar["enabled"] != false {
		t.Fatalf("off: recOn %v settings %v", s.recOn, ar)
	}
}
