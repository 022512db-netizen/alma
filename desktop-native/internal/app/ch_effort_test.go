package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// A channel's thinking effort is picked beside its model and saved in
// the channel's own settings, where the server reads it (Discord:
// SleepyJoe).
func TestChannelEffortPicker(t *testing.T) {
	sh := newSettingsHarness(t, "channels", 900)
	pageState[chState](&sh.a.sw, "channels").tab = "telegram"
	chUpdate(&sh.a.sw, "telegram", "enabled", true)
	sh.frames(20)
	click := func(s string) {
		t.Helper()
		var r, ok = sh.tt.Find(s)
		if !ok {
			sh.tt.Scroll(600, 450, 0, 400)
			sh.frames(10)
			r, ok = sh.tt.Find(s)
		}
		if !ok {
			t.Fatalf("%q not shown: %q", s, sh.tt.Texts())
		}
		sh.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		sh.frames(20)
	}
	click("Default effort")
	if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, sh.tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "ch-effort-open.png"), b.Bytes(), 0o644)
	}
	click("Extra High")
	if got := sh.a.sw.str("telegram.reasoningEffort"); got != "xhigh" {
		t.Fatalf("telegram.reasoningEffort = %q, want xhigh", got)
	}
	if got := sh.a.sw.str("telegram.defaultModel"); got != "" {
		t.Fatalf("the model changed with the effort: %q", got)
	}
	if _, ok := sh.tt.Find("Extra High"); !ok {
		t.Fatalf("the picked effort isn't shown: %q", sh.tt.Texts())
	}
	if dir := os.Getenv("ALMA_SETTINGS_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, sh.tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "ch-effort-set.png"), b.Bytes(), 0o644)
	}
}
