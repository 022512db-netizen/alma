package app

// Small pieces the herdr screen views share (H3).

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtShadowSm is Tailwind's shadow-sm.
func hdtShadowSm(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1))
}

// hdtGhost is a ghost icon button: box bs, icon is, radius rad, fg its
// color at rest (hover goes to hoverFg on hoverBg).
func hdtGhost(c *ui.Context, icon *ui.SVG, bs, is, rad float32, fg, hoverFg, hoverBg ui.Color, label string, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Size(bs, bs).Radius(rad).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Disabled(disabled)
	if label != "" {
		b.Label(label) // z6: no tooltip here; callers add origin's title= (z6Title)
	}
	col := fg
	if b.Hovered() && !disabled {
		b.Background(hoverBg)
		col = hoverFg
	}
	// disabled:opacity-50 is Disabled's own (mygo's ownAlpha).
	b.Transition(colorFade(hoverDuration))
	col = fadeColor(b, fgKey{}, col, hoverDuration)
	return b.Children(func() { ui.Icon(c, icon).Size(is, is).TextColor(col) })
}

// hdtPopover is a shadcn PopoverContent of width w and padding pad, below
// trig and aligned to its end when end.
func hdtPopover(c *ui.Context, p *theme.Palette, trig ui.Element, open *bool, pres *presence, w, pad float32, end bool, fn func(panel ui.Element)) {
	shown := pres.shown(*open)
	if !shown {
		return
	}
	isOpen := *open
	ui.PopoverBase(c, trig, &shown, func(panel ui.Element) {
		if end {
			panel.AttachTo(trig, ui.AnchorBottomRight, ui.AnchorTopRight)
		}
		panel.Margin(4, 0, 0, 0).Width(w).Padding(pad).Radius(radiusMd).Clip().Background(p.Popover).Border(1, p.Border).
			TextColor(p.PopoverForeground).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		ox := float32(0)
		if end {
			ox = 1
		}
		pres.radix(panel, isOpen, 0, -slide, ox, 0)
		fn(panel)
	})
	if isOpen && !shown {
		*open = false
	}
}

// hdtMenuRow is a popover row: flex gap-2 rounded-md px-2 py-1.5
// text-[13px] hover:bg-muted, a size-3.5 muted icon, the label, and what
// trails it.
func hdtMenuRow(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string, trail func()) ui.Element {
	b := ui.ButtonBase(c).FillWidth().Gap(6.5).Padding(4.875, 6.5).Radius(radiusMd).AlignItems(ui.Center).Label(label)
	if b.Hovered() {
		b.Background(p.Muted)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(11.375, 11.375).TextColor(p.MutedForeground).Shrink(0)
		}
		// z6: text-[13px] leaves the body's density line height (1.4/1.5/1.65)
		ui.Text(c, label).FontSize(13).LineHeight(czDenLH()).TextColor(p.PopoverForeground).Grow(1).TextAlign(ui.Start).MaxLines(1)
		if trail != nil {
			trail()
		}
	})
}
