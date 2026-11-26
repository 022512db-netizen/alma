package app

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// JetBrains Mono comes with the app (Discord: fengweilin): registered as a
// monospaced family, drawn when a terminal's font setting names it, and
// shipped with its license.
func TestTerminalFontBundled(t *testing.T) {
	theme.RegisterFonts()
	i := slices.IndexFunc(ui.FontFamilies(), func(f ui.FontFamily) bool { return f.Name == theme.FontTerminal })
	if i < 0 {
		t.Fatalf("%s is not a font family", theme.FontTerminal)
	}
	if f := ui.FontFamilies()[i]; !f.Registered || !f.Monospaced {
		t.Fatalf("%s: %+v, want registered and monospaced", theme.FontTerminal, f)
	}
	// Its advance is 600/1000 em; Menlo's, the default, 1233/2048.
	for _, family := range []string{theme.FontTerminal, herdr.TerminalFontStack(theme.FontTerminal, nil)} {
		for _, s := range []string{"W", "i", "m"} {
			g := ui.Shape(s, ui.Font{Family: family, Size: 100})
			if len(g) != 1 || math.Abs(float64(g[0].Advance)-60) > .05 {
				t.Fatalf("%q in %q: %+v, want one glyph 60 wide", s, family, g)
			}
		}
		if g := ui.Shape("W", ui.Font{Family: family, Size: 100, Weight: 700}); len(g) != 1 || math.Abs(float64(g[0].Advance)-60) > .05 {
			t.Fatalf("bold W in %q: %+v", family, g)
		}
	}
	for _, want := range []string{"SIL OPEN FONT LICENSE Version 1.1", "The JetBrains Mono Project Authors"} {
		if !strings.Contains(theme.JetBrainsMonoLicense, want) {
			t.Fatalf("the bundled license lacks %q", want)
		}
	}
}

func TestUISFontList(t *testing.T) {
	got := uiSFontList([]string{"JetBrains Mono"}, []string{"Andale Mono", "jetbrains mono", "Menlo"})
	if want := []string{"JetBrains Mono", "Andale Mono", "Menlo"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	sys := []string{"Menlo"}
	if got := uiSFontList(nil, sys); !slices.Equal(got, sys) {
		t.Fatalf("no bundled: %q", got)
	}
}

// Settings → Terminal → Font Family offers JetBrains Mono, which the
// system's list doesn't have, and picking it sets terminal.fontFamily.
func TestTerminalFontPicker(t *testing.T) {
	sh := newSettingsHarness(t, "ui", 4200)
	s := &sh.a.sw
	s.set("terminal.fontFamily", "Courier New")
	sh.frames(20)
	if err := sh.tt.Click("Courier New"); err != nil {
		t.Fatalf("no terminal font picker: %v (%q)", err, sh.tt.Texts())
	}
	sh.frames(20)
	if err := sh.tt.Click(theme.FontTerminal); err != nil {
		t.Fatalf("%s is not offered: %v (%q)", theme.FontTerminal, err, sh.tt.Texts())
	}
	sh.frames(10)
	if v := s.str("terminal.fontFamily"); v != theme.FontTerminal {
		t.Fatalf("terminal.fontFamily = %q after picking %s", v, theme.FontTerminal)
	}
}
