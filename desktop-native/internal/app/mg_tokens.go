package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Magpie's geometry (magpie internal/gui/assets/app.css), the one design
// language Alma draws in: CSS px are DIPs.
const (
	mgText         = 13   // body, sidebar rows
	mgTextMenu     = 12.5 // .pop li, .seg button
	mgTextSub      = 11.5 // .row .sub, side-gw
	mgTextLabel    = 11   // .nav-gl group labels
	mgRowH         = 30   // .pop li, a sidebar row
	mgRowRadius    = 7
	mgNavSubH      = 28 // .nav-sub > button (26), and a line's air
	mgNavSubRadius = 6
	mgPopRadius    = 11 // .pop
	mgCardRadius   = 12 // .list
	mgIconBtn      = 26 // .icon
)

// popAlpha is --pop-bg's opacity: frosted, over BackdropBlur(24).
func popAlpha(p *theme.Palette) float32 {
	if p.Dark {
		return 0.96
	}
	return 0.94
}

// lineSoft is --line-2: the rule between rows in a list.
func lineSoft(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#2c2c32")
	}
	return ui.Hex("#ececf0")
}

// sbOnLook is Magpie's open page in the sidebar: --card on the sidebar's
// --bg. Dark lifts it by --seg-edge (a top light and a 1px fall); light has
// no shadow at all, only a hairline ring round the white.
func sbOnLook(row ui.Element, p *theme.Palette) {
	row.Background(p.SidebarAccent)
	if p.Dark {
		row.InsetShadow(0, 0.5, 0, 0, ui.RGBA(255, 255, 255, 0.08)).FloatShadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.3))
		return
	}
	row.Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, 0.07))
}

// sbSideOnLook marks the side chat row currently open in the right-dock Side
// chat tab while its parent stays active in the main pane (Discord: 南京最清纯).
// A monochrome tint plus hairline ring keeps it visibly selected and distinct
// from the parent row without competing for the list's single sliding pill.
func sbSideOnLook(row ui.Element, p *theme.Palette) {
	if p.Dark {
		row.Background(p.Foreground.Alpha(0.06)).Shadow(0, 0, 0, 1, p.Foreground.Alpha(0.14))
		return
	}
	row.Background(p.Foreground.Alpha(0.05)).Shadow(0, 0, 0, 1, p.Foreground.Alpha(0.11))
}

// sbHoverFill is a sidebar row under the pointer: --pill on --bg.
func sbHoverFill(p *theme.Palette) ui.Color { return p.Muted }

// sbRowWeight: the open page's name at 500, the rest at 400.
func sbRowWeight(active bool) int {
	if active {
		return 500
	}
	return 400
}

// mgCtlFg is --ctl-fg: a control's quiet words (a text button, the other
// views of a switch), darker than --muted.
func mgCtlFg(p *theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#a1a1aa")
	}
	return ui.Hex("#63636b")
}
