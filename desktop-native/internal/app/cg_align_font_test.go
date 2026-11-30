package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// With a Chinese or Japanese UI the root's CJK stack starts with the User
// Interface font (ui.fontFamily), else the sidebar, composer and title bar
// kept the system face while only messages followed the setting.
// Reported by @Xezn_w on X.
func TestCgDocFontUIFont(t *testing.T) {
	prev := i18n.Language()
	defer i18n.SetLanguage(prev)

	i18n.SetLanguage("zh")
	lang, f := cgDocFont("Noto Serif CJK SC")
	if !strings.HasPrefix(lang, "zh") || !strings.HasPrefix(f, "Noto Serif CJK SC, system-ui") || !strings.Contains(f, "Microsoft YaHei") {
		t.Fatalf("zh with a UI font: %q %q", lang, f)
	}
	if _, f := cgDocFont(""); f != cgDocFonts[cgDocLang()] {
		t.Fatalf("zh without a UI font: %q", f)
	}

	i18n.SetLanguage("ja")
	if _, f := cgDocFont("LXGW WenKai"); !strings.HasPrefix(f, "LXGW WenKai, system-ui, Hiragino Sans") {
		t.Fatalf("ja with a UI font: %q", f)
	}

	i18n.SetLanguage("en")
	if _, f := cgDocFont("Noto Serif CJK SC"); f != "" {
		t.Fatalf("en sets the root's font: %q (the theme's font carries it)", f)
	}
}
