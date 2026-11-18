package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestTerminalNameInAppLanguage(t *testing.T) {
	defer i18n.SetLanguage("en")
	for _, tc := range []struct{ lang, in, want string }{
		{"en", "Terminal 2", "Terminal 2"},
		{"zh", "Terminal 2", "终端 2"},
		{"ja", "Terminal 12", "ターミナル 12"},
		{"zh", "Terminal", "Terminal"},
		{"zh", "Terminal x", "Terminal x"},
		{"zh", "npm run dev", "npm run dev"},
	} {
		i18n.SetLanguage(tc.lang)
		if got := artTermName(tc.in); got != tc.want {
			t.Errorf("%s %q: got %q, want %q", tc.lang, tc.in, got, tc.want)
		}
	}
}
