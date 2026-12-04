package app

import (
	"strings"
	"testing"
)

// A widget's page follows the theme in place (Discord: starryard): the
// theme's rules sit in their own style, which bpgThemeJS swaps.
func TestBpgThemeInPlace(t *testing.T) {
	light := bpgThemeSnap{dark: false, vars: ":root { --background: #abcdef; }", retro: ""}
	dark := bpgThemeSnap{dark: true, vars: ":root { --background: #123457; }", retro: ""}
	head := bpgHead(light)
	if !strings.Contains(head, `<style id="alma-theme">`+bpgThemeRules(light)+`</style>`) {
		t.Fatalf("head lacks the theme style: %s", head[len(head)-300:])
	}
	if strings.Count(head, "--background: #abcdef") != 1 {
		t.Fatalf("theme vars should appear once")
	}
	js := bpgThemeJS(dark)
	if !strings.Contains(js, ")(true,") || !strings.Contains(js, "#123457") || !strings.Contains(js, "alma-theme") {
		t.Fatalf("bad theme js: %s", js)
	}
	if !strings.Contains(bpgThemeJS(light), ")(false,") {
		t.Fatalf("light js should clear dark")
	}
	if light == dark {
		t.Fatalf("snapshots must differ")
	}
}
