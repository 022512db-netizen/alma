package app

import "testing"

// Live translation's target, never set, follows the text selection's
// "Translate into", or else the UI language (Discord: humorce).
func TestLiveTranslateTargetFollowsTranslateInto(t *testing.T) {
	for in, want := range map[string]string{"zh-CN": "zh-Hans", "zh-TW": "zh-Hant", "zh": "zh-Hans", "en": "en", "ja": "ja", "ko": "ko", "xx": "zh-Hans"} {
		if got := ltDefaultTarget(in); got != want {
			t.Errorf("ltDefaultTarget(%q) = %q, want %q", in, got, want)
		}
	}
	a := &App{settingsTree: map[string]any{"general": map[string]any{"translateTo": "ja"}}}
	if _, dst := a.ltLangs(); dst != "ja" {
		t.Errorf("unset target with Translate into ja = %q", dst)
	}
	a.settingsTree["liveTranslation"] = map[string]any{"target": "fr"}
	if _, dst := a.ltLangs(); dst != "fr" {
		t.Errorf("a target of its own = %q, want fr", dst)
	}
}
