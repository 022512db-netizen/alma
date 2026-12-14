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

// Grok Build paints its entire screen #141414 with explicit bright text and
// borders. In Light Mode paintColors must keep Grok's dark canvas instead of
// turning blank/muted cells white while leaving bright/border runs black.
func TestHdtPaintColorsGrokDarkCanvasLightTheme(t *testing.T) {
	light := &theme.Palette{Background: ui.RGB(255, 255, 255), Foreground: ui.RGB(20, 20, 20)}
	grokScreen := "\x1b[48;2;20;20;20m\x1b[38;2;51;51;51m╭──────────────────────────────╮\x1b[0m\n" +
		"\x1b[48;2;20;20;20m\x1b[38;2;225;225;225m  Do you trust this directory? \x1b[0m\n" +
		"\x1b[48;2;20;20;20m\x1b[38;2;120;120;120m  /private/tmp/app             \x1b[0m\n" +
		"\x1b[48;2;20;20;20m\x1b[38;2;224;175;104m  Grok Build may modify files  \x1b[0m\n" +
		"\x1b[48;2;20;20;20m\x1b[38;2;51;51;51m╰──────────────────────────────╯\x1b[0m"
	lines := herdr.AnsiLines(grokScreen)
	bg, fg, ok := herdr.ScreenBackground(lines)
	if !ok {
		t.Fatal("expected ScreenBackground ok for Grok screen")
	}
	st := &hdtScreenState{paintBg: bg, paintFg: fg, paintOK: ok, paintOwn: herdr.ScreenOwnsDarkText(lines, bg)}
	if !st.paintOwn {
		t.Fatal("expected ScreenOwnsDarkText true for Grok dark canvas")
	}
	gotBg, gotFg, gotOK := st.paintColors(light)
	if !gotOK || gotBg != ui.RGB(20, 20, 20) || gotFg != ui.RGB(230, 230, 230) {
		t.Fatalf("grok paintColors = (%v, %v, %v), want (#141414, #e6e6e6, true)", gotBg, gotFg, gotOK)
	}

	// Codex's tall composer uses default-color text on dark grey: still becomes light panel.
	codexScreen := "\x1b[48;2;59;63;70m  line one  \x1b[0m\n\x1b[48;2;59;63;70m  line two  \x1b[0m\n\x1b[48;2;59;63;70m  line three  \x1b[0m"
	clines := herdr.AnsiLines(codexScreen)
	cbg, cfg, cok := herdr.ScreenBackground(clines)
	cst := &hdtScreenState{paintBg: cbg, paintFg: cfg, paintOK: cok, paintOwn: herdr.ScreenOwnsDarkText(clines, cbg)}
	if cst.paintOwn {
		t.Fatal("expected ScreenOwnsDarkText false for Codex default-fg composer")
	}
	cGotBg, cGotFg, _ := cst.paintColors(light)
	wantPanel := light.Background.Mix(light.Foreground, 0.06)
	if cGotBg != wantPanel || cGotFg != light.Foreground {
		t.Fatalf("codex paintColors = (%v, %v), want (%v, %v)", cGotBg, cGotFg, wantPanel, light.Foreground)
	}
}

func TestHdsWsMachineTag(t *testing.T) {
	localOnly := herdr.Snapshot{
		Workspaces: []herdr.Workspace{{ID: "hc:1", Label: "alma"}},
	}
	if got := hdsWsMachine(localOnly, nil, &localOnly.Workspaces[0]); got != "" {
		t.Fatalf("single machine should omit tag, got %q", got)
	}
	mixed := herdr.Snapshot{
		Workspaces: []herdr.Workspace{
			{ID: "hc:1", Label: "alma"},
			{ID: "hc:2", Label: "alma", Machine: "mac2"},
		},
	}
	host := &herdr.Host{ID: "h1", Label: "HQ", Remote: true}
	if got := hdsWsTitle(mixed, host, &mixed.Workspaces[0]); got != "alma · HQ" {
		t.Fatalf("local colliding ws title = %q, want alma · HQ", got)
	}
	if got := hdsWsTitle(mixed, host, &mixed.Workspaces[1]); got != "alma · mac2" {
		t.Fatalf("remote ws title = %q, want alma · mac2", got)
	}
}
