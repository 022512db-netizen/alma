package text

import "testing"

// An English Windows with a Chinese language pack has the regional formats
// of en-US: Han characters go to the first of the user's languages that
// writes them, not to the Japanese glyphs of en-US's fallback.
func TestHanLocale(t *testing.T) {
	for _, tc := range []struct {
		name    string
		locales []string
		want    string
	}{
		{"formats write Han", []string{"zh-CN", "en-US"}, "zh-CN"},
		{"English UI, Chinese pack", []string{"en-US", "en-US", "zh-CN"}, "zh-CN"},
		{"traditional Chinese", []string{"en-GB", "zh-Hant-TW"}, "zh-Hant-TW"},
		{"the first Han language counts", []string{"en-US", "ja-JP", "zh-CN"}, "ja-JP"},
		{"Korean", []string{"en-US", "ko-KR"}, "ko-KR"},
		{"Cantonese", []string{"fr-FR", "yue-HK"}, "yue-HK"},
		{"none writes Han", []string{"en-US", "de-DE", ""}, ""},
		{"nothing", nil, ""},
	} {
		if got := hanLocale(tc.locales...); got != tc.want {
			t.Errorf("%s: hanLocale(%q) = %q, want %q", tc.name, tc.locales, got, tc.want)
		}
	}
}

// Han characters in an English text take the engine's locale (a run of
// ""), which hanLocale now picks; Han in a Chinese text keeps its own.
func TestLangRunsHanInEnglish(t *testing.T) {
	runs := langRuns([]rune("Hi 你好"), "en", nil)
	if len(runs) != 1 || runs[0] != (langRun{3, 5, ""}) {
		t.Fatalf("langRuns = %+v, want the two Han runes in the engine's locale", runs)
	}
	if runs := langRuns([]rune("Hi 你好"), "zh-CN", nil); runs != nil {
		t.Fatalf("langRuns in Chinese = %+v, want none", runs)
	}
}
