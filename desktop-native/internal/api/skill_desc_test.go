package api

import "testing"

// Discord (xiaoyumuxi): a skill's description follows the UI language.
func TestSkillDescriptionByLanguage(t *testing.T) {
	d := map[string]string{"zh": "简体", "zh-TW": "繁體", "ja": "日本語"}
	for _, c := range []struct{ tag, lang, want string }{
		{"zh-CN", "zh", "简体"},
		{"zh-TW", "zh", "繁體"},
		{"zh-HK", "zh", "繁體"},
		{"ja", "ja", "日本語"},
		{"en", "en", ""},
	} {
		if got := skillDescription(d, c.tag, c.lang); got != c.want {
			t.Errorf("%s: got %q, want %q", c.tag, got, c.want)
		}
	}
	if skillDescription(nil, "zh", "zh") != "" {
		t.Error("nil map")
	}
}
