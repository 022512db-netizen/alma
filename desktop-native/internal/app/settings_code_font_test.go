package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → User Interface → Appearance → Code Font offers the bundled
// monospace faces and system fonts, picks ui.codeFontFamily, and propagates it
// to inline code, fenced code blocks, user bubbles, Herdr markdown and GenUI
// widgets (Discord: aLezy).
func TestCodeFontPickerAndPropagation(t *testing.T) {
	sh := newSettingsHarness(t, "ui", 4200)
	s := &sh.a.sw
	sh.a.settingsTree = map[string]any{"general": map[string]any{"theme": "dark"}}
	// Let the initial async system-font fetch settle before injecting mock system fonts.
	sh.frames(25)
	uiSState(s).fonts = []string{"Fira Code", "Maple Mono"}
	uiSState(s).fontsAsked = true
	uiSState(s).fontsLoading = false
	sh.frames(5)

	if err := sh.tt.Click("Default (Ioskeley Mono)"); err != nil {
		t.Fatalf("no code font picker: %v (%q)", err, sh.tt.Texts())
	}
	sh.frames(15)
	if err := sh.tt.Click("Maple Mono"); err != nil {
		t.Fatalf("Maple Mono is not offered: %v (%q)", err, sh.tt.Texts())
	}
	sh.frames(10)
	if v := s.str("ui.codeFontFamily"); v != "Maple Mono" {
		t.Fatalf("ui.codeFontFamily = %q after picking Maple Mono", v)
	}

	// Settings search locates the Code Font row in User Interface → Appearance.
	found := false
	for _, h := range sh.a.settingsSearch("code font") {
		if h.tab == "ui" && h.anchor == "settings-ui-code-font" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf(`settingsSearch("code font") did not hit settings-ui-code-font`)
	}

	// Simulate persisted setting applied to the main app window.
	sh.a.settingsTree = map[string]any{
		"general": map[string]any{"theme": "dark"},
		"ui":      map[string]any{"codeFontFamily": "Maple Mono"},
	}
	if got := sh.a.uiCodeFont(); got != "Maple Mono" {
		t.Fatalf("uiCodeFont() = %q, want Maple Mono", got)
	}
	ms := sh.a.msgMarkdown(paletteDark)
	if got := sh.a.md.Theme.CodeFont; got != "Maple Mono" {
		t.Fatalf("a.md.Theme.CodeFont = %q, want Maple Mono", got)
	}
	if got := ms.prose.Theme.CodeFont; got != "Maple Mono" {
		t.Fatalf("prose CodeFont = %q, want Maple Mono", got)
	}
	if got := ms.think.Theme.CodeFont; got != "Maple Mono" {
		t.Fatalf("think CodeFont = %q, want Maple Mono", got)
	}
	if got := sh.a.mzUserOptions(paletteDark).Theme.CodeFont; got != "Maple Mono" {
		t.Fatalf("user bubble CodeFont = %q, want Maple Mono", got)
	}
	if got := sh.a.hdcMarkdown(paletteDark).reply.Theme.CodeFont; got != "Maple Mono" {
		t.Fatalf("herdr reply CodeFont = %q, want Maple Mono", got)
	}
	if snap := sh.a.bpgTheme(paletteDark); !strings.Contains(snap.vars, `--font-mono: "Maple Mono",`) {
		t.Fatalf("genui --font-mono missing Maple Mono: %s", snap.vars)
	}

	// Resetting ui.codeFontFamily reverts every surface to theme.FontMono.
	sh.a.settingsTree = map[string]any{
		"general": map[string]any{"theme": "dark"},
		"ui":      map[string]any{"codeFontFamily": ""},
	}
	ms2 := sh.a.msgMarkdown(paletteDark)
	if got := ms2.prose.Theme.CodeFont; got != theme.FontMono {
		t.Fatalf("reverted prose CodeFont = %q, want %q", got, theme.FontMono)
	}
	if got := sh.a.mzUserOptions(paletteDark).Theme.CodeFont; got != theme.FontMono {
		t.Fatalf("reverted user bubble CodeFont = %q, want %q", got, theme.FontMono)
	}
	if got := sh.a.hdcMarkdown(paletteDark).reply.Theme.CodeFont; got != theme.FontMono {
		t.Fatalf("reverted herdr reply CodeFont = %q, want %q", got, theme.FontMono)
	}
	if snap := sh.a.bpgTheme(paletteDark); strings.Contains(snap.vars, "--font-mono:") {
		t.Fatalf("reverted genui should not override --font-mono: %s", snap.vars)
	}
}

func TestBpgCSSFontSanitization(t *testing.T) {
	if got := bpgCSSFont(`"Maple Mono", monospace`); got != `"Maple Mono", monospace` {
		t.Fatalf("got %q", got)
	}
	if got := bpgCSSFont(`Bad;color:red{x}`); got != `"Badcolor:redx"` {
		t.Fatalf("unsanitized CSS injection: %q", got)
	}
}
