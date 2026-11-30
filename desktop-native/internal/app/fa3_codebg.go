package app

// fa3_codebg.go: the code views' backgrounds follow the theme, as
// CodeRenderer / FilePreview's color-mix(in srgb, var(--muted) 80% | 30%,
// var(--background)) does under every scheme (the former artCodeBg kept the default
// theme's mix), and ZipPreview's highlighted file keeps Shiki's own <pre>
// block (the scheme's editor.background) inside that tint, p-2 in.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa3CodeBg is the code views' tint: muted 80% (light) or 30% (dark) in
// the background.
func fa3CodeBg(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Muted.Mix(p.Background, 0.7)
	}
	return p.Muted.Mix(p.Background, 0.2)
}

// fa3ShikiBg is a highlighted <pre>'s background: the base46 scheme's
// base00 (generateShikiTheme's editor.background), else one-light's or
// one-dark-pro's.
func fa3ShikiBg(dark bool) ui.Color {
	s := x2Slot(dark)
	if s.b16 != nil {
		if v := s.b16["base00"]; v != "" {
			return ui.Hex(v)
		}
		if s.typ == "dark" {
			return ui.Hex(w2B16Dark["base00"])
		}
		return ui.Hex(w2B16Light["base00"])
	}
	if dark {
		return ui.Hex("#1d1e21")
	}
	return ui.Hex("#fafafa")
}

// fa3ZipPre paints the <pre>'s block of a zip file's code inside the w × h
// tint, p-2 in. The <pre> is a block as wide as the view: a long line's
// overflow runs past it, as in Electron.
func fa3ZipPre(c *ui.Context, dark bool, w, h float32) {
	ui.Box(c.Key("fa3-pre")).Absolute().Top(6.5).Left(6.5).Size(max(w-13, 0), max(h-13, 0)).Background(fa3ShikiBg(dark))
}
