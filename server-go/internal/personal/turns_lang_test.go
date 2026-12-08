package personal

import "testing"

// The failure notice follows Settings → General → Language when it names one
// (Discord: humorce); "", auto and system leave it to the user's words.
func TestUILanguageIsChinese(t *testing.T) {
	for tag, want := range map[string][2]bool{
		"": {false, false}, "auto": {false, false}, "system": {false, false},
		"en": {false, true}, "ja": {false, true}, "zh": {true, true}, "zh-CN": {true, true}, "zh-Hant": {true, true},
	} {
		if zh, set := uiLanguageIsChinese(tag); zh != want[0] || set != want[1] {
			t.Errorf("%q: zh %v set %v", tag, zh, set)
		}
	}
}
