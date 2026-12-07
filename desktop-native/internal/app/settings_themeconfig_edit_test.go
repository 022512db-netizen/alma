package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Editing a saved theme shows its own four colours in Simple mode, not the
// defaults (Discord: zvc).
func TestThemeEditorOpensWithSavedSimpleColors(t *testing.T) {
	saved := tcSimple{"#FAF9F5", "#141413", "#B34F2E", "#788C5D"}
	b30, b16 := tcGenerate(saved, "light")
	var e tcEditor
	e.open(&api.CustomTheme{Name: "zvc", DisplayName: "zvc", Type: "light", Base30: b30, Base16: b16})
	if e.simple != saved {
		t.Fatalf("simple = %+v, want the saved %+v", e.simple, saved)
	}
	if e.mode != "simple" {
		t.Fatalf("mode = %q, want simple for a theme made in Simple mode", e.mode)
	}
	// Opening must not regenerate (and so not rewrite) the saved scheme.
	e.regen()
	if e.base30["one_bg"] != b30["one_bg"] || e.base16["base0F"] != b16["base0F"] {
		t.Fatal("opening rewrote the saved scheme")
	}
}

func TestThemeEditorOpensTunedThemeInAdvanced(t *testing.T) {
	b30, b16 := tcGenerate(tcSimple{"#1a1b26", "#c0caf5", "#7aa2f7", "#9ece6a"}, "dark")
	b30["red"] = "#ff0000" // tuned by hand in Advanced
	var e tcEditor
	e.open(&api.CustomTheme{Name: "tuned", Type: "dark", Base30: b30, Base16: b16})
	if e.mode != "advanced" {
		t.Fatalf("mode = %q, want advanced for a hand-tuned theme", e.mode)
	}
	if e.simple.background != "#1a1b26" || e.simple.accent != "#7aa2f7" {
		t.Fatalf("simple = %+v, want the theme's own colours", e.simple)
	}
	e.regen()
	if e.base30["red"] != "#ff0000" {
		t.Fatal("opening in Advanced regenerated the hand-tuned colours")
	}
}

func TestThemeEditorNewThemeStartsSimpleWithDefaults(t *testing.T) {
	var e tcEditor
	e.open(nil)
	if e.mode != "simple" || e.simple != tcDefaultSimple {
		t.Fatalf("new theme: mode %q simple %+v", e.mode, e.simple)
	}
}
