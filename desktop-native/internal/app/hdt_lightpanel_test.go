package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// codex's approval panel in a light theme: its dark grey under default-color
// text is drawn as a light panel; colored text keeps its own background,
// and a dark theme keeps everything.
func TestHdtLightPanel(t *testing.T) {
	light := &theme.Palette{Background: ui.RGB(255, 255, 255), Foreground: ui.RGB(20, 20, 20)}
	dark := &theme.Palette{Dark: true, Background: ui.RGB(20, 20, 20), Foreground: ui.RGB(230, 230, 230)}
	panel := herdr.Color{Kind: herdr.ColorRGB, R: 59, G: 63, B: 70}
	panelBg := ui.RGB(59, 63, 70)
	want := light.Background.Mix(light.Foreground, 0.06)

	plain := herdr.AnsiStyle{Bg: panel}
	if got := hdtLightPanel(light, plain, panel, panelBg); got != want {
		t.Fatalf("default text on a dark grey panel: %v, want %v", got, want)
	}
	dim := herdr.AnsiStyle{Bg: panel, Fg: herdr.Color{Kind: herdr.ColorSecondary}, Dim: true}
	if got := hdtLightPanel(light, dim, panel, panelBg); got != want {
		t.Fatalf("dim text: %v, want %v", got, want)
	}
	own := herdr.AnsiStyle{Bg: panel, Fg: herdr.Color{Kind: herdr.ColorRGB, R: 240, G: 240, B: 240}}
	if got := hdtLightPanel(light, own, panel, panelBg); got != panelBg {
		t.Fatalf("the program's own light text keeps its panel: %v", got)
	}
	// codex's unfocused composer (the /btw side chat while the main one has
	// focus): mid grey text of its own on a dark grey panel.
	unfocused := herdr.Color{Kind: herdr.ColorRGB, R: 40, G: 40, B: 40}
	greyText := herdr.AnsiStyle{Bg: unfocused, Fg: herdr.Color{Kind: herdr.ColorRGB, R: 147, G: 147, B: 147}}
	if got := hdtLightPanel(light, greyText, unfocused, ui.RGB(40, 40, 40)); got != want {
		t.Fatalf("an unfocused composer's grey text: %v, want %v", got, want)
	}
	hued := herdr.AnsiStyle{Bg: panel, Fg: herdr.Color{Kind: herdr.ColorRGB, R: 246, G: 226, B: 120}}
	if got := hdtLightPanel(light, hued, panel, panelBg); got != panelBg {
		t.Fatalf("colored text keeps its panel: %v", got)
	}
	blue := herdr.Color{Kind: herdr.ColorRGB, R: 30, G: 60, B: 140}
	if got := hdtLightPanel(light, herdr.AnsiStyle{Bg: blue}, blue, ui.RGB(30, 60, 140)); got != ui.RGB(30, 60, 140) {
		t.Fatalf("a colored background stays: %v", got)
	}
	if got := hdtLightPanel(dark, plain, panel, panelBg); got != panelBg {
		t.Fatalf("a dark theme keeps the panel: %v", got)
	}
}
