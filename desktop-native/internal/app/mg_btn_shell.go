package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mgBtnShell is mgBtn's frame for the few text buttons whose label needs
// company mgBtn doesn't draw (a trailing ↵ or shortcut chip): the same
// height, padding, radius, fill, hover, press, density and retro skins.
// The caller fills it with its children in fg.
func mgBtnShell(c *ui.Context, p *theme.Palette, v btnVariant, sm, disabled bool, label string) (ui.Element, ui.Color) {
	h, px := float32(swControlH), float32(sgButtonX)
	if sm || v == btnOutlineSm {
		h, px = 26, sgButtonSmX
	}
	b := ui.ButtonBase(c).Height(h).Padding(0, px).Radius(radiusSm).Justify(ui.Center).AlignItems(ui.Center).Gap(sgIconX).
		Label(label).Disabled(disabled)
	polDenBtn(b, h, false) // ui.density (sx)
	hovered := b.Hovered() && !disabled
	bg, fg := btnColors(p, v, hovered)
	b.Background(bg)
	wv := v
	if wv == btnDanger {
		wv = btnGhost // retro skins leave it a text button
	}
	fg = w3Button(b, wv, hovered, b.Pressed() && !disabled, fg) // w3_retro.go
	mgPress(b, .96, b.Pressed() && !disabled)
	b.Transition(colorFade(hoverDuration))
	return b, fg
}
