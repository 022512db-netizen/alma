package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hoverFill is a ghost or outline control's hover surface (shadcn
// `hover:bg-accent`). A dark theme's accent is its green (base46 `green`,
// One Dark #98c379), which turned every hovered button green, so dark
// themes hover on Muted, as menus already do; a light theme's accent is a
// neutral grey and stays.
func hoverFill(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Muted
	}
	return p.Accent
}

// hoverText is the text on hoverFill.
func hoverText(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Foreground
	}
	return p.AccentForeground
}

// rowHover is a list row's hover wash: visible on a glass popover as on
// a card, where a 3–4% wash of the text colour vanished.
func rowHover(p *theme.Palette) ui.Color {
	if p.Dark {
		return p.Foreground.Alpha(0.09) // Magpie's --pill on --card
	}
	return p.Foreground.Alpha(0.06)
}

// popShadow gives a floating menu, dropdown, or popover a restrained, tucked
// elevation shadow instead of a wide 44pt halo: negative spread keeps the drop
// tucked cleanly beneath the panel without darkening surrounding text or
// toolbars, paired with a crisp contact edge. In light mode ui.FlatShadows
// drops the blur so the 1px border edges it.
func popShadow(el ui.Element, p *theme.Palette) ui.Element {
	if p.Dark {
		return el.FloatShadow(0, 4, 12, -3, ui.RGBA(0, 0, 0, 0.28)).
			FloatShadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.16))
	}
	return el.FloatShadow(0, 4, 12, -3, ui.RGBA(20, 22, 30, 0.12)).
		FloatShadow(0, 1, 3, 0, ui.RGBA(20, 22, 30, 0.06))
}

// tipShadow gives a tooltip or compact floating pill a tight contact lift
// instead of a menu's 44pt popover blur: a 44pt blur offset 16pt down on a
// small tooltip spreads into a wide dark circle over the button and toolbar
// beneath it. In light mode ui.FlatShadows drops the blur so the 1px border
// edges it.
func tipShadow(el ui.Element, p *theme.Palette) ui.Element {
	if p.Dark {
		return el.FloatShadow(0, 2, 6, -1, ui.RGBA(0, 0, 0, 0.25)).
			FloatShadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.18))
	}
	return el.FloatShadow(0, 2, 6, -1, ui.RGBA(20, 22, 30, 0.12)).
		FloatShadow(0, 1, 2, 0, ui.RGBA(20, 22, 30, 0.06))
}

// rowMenuHover is an action menu's row under the pointer (the sidebar's
// More menu): Magpie's .row-menu hovers in --pill, a neutral grey.
func rowMenuHover(p *theme.Palette) ui.Color {
	if p.Sel.A != 0 {
		return p.Muted
	}
	return rowHover(p)
}

// menuHover is a menu or picker row under the pointer: Magpie's --sel, the
// accent's faint wash, where a list row in a card takes rowHover's grey.
func menuHover(p *theme.Palette) ui.Color {
	if p.Sel.A != 0 {
		return p.Sel
	}
	return rowHover(p)
}

// lightScrimA is Magpie's .modal backdrop, rgba(0,0,0,.28), of 255.
const lightScrimA uint8 = 71

// lightScrim is a dialog's backdrop tint as the light look draws it: a
// black wash no deeper than Magpie's .modal, so a palette or a confirm
// dims the white window rather than sinking it into grey. Dark keeps its
// own, and a tint that is not a black wash (a frosted panel's) is left be.
func lightScrim(tint ui.Color) ui.Color {
	if !ui.FlatShadows || tint.R > 24 || tint.G > 24 || tint.B > 24 {
		return tint
	}
	tint.A = min(tint.A, lightScrimA)
	return tint
}

// pillHover is --pill-hover: a hovered pill's fill and a chosen list row's
// (settings lists, pickers). A dark base46 scheme's accent is its green, so
// every chosen row drew bright green (Discord: Alex, on Omarchy); a
// coloured accent gives way to a step up from Muted, in the theme's own
// greys. A neutral accent (Alma's own themes, light schemes) stays.
func pillHover(p *theme.Palette) ui.Color {
	if !p.Dark || !chromatic(p.Accent) {
		return p.Accent
	}
	return p.Muted.Mix(p.Foreground, 0.08)
}

// chromatic is whether c is a colour rather than a grey.
func chromatic(c ui.Color) bool {
	hi := max(c.R, c.G, c.B)
	lo := min(c.R, c.G, c.B)
	return int(hi)-int(lo) > 24
}
