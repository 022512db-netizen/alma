package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// ux23Reveal is the eye beside a secret field: pressed, the field shows
// what was typed, so a pasted key can be checked before it is saved
// (T3Code #35783). The field stays masked until it is pressed, and each
// time the form opens again.
func ux23Reveal(c *ui.Context, p *theme.Palette, show *bool, h float32) {
	icon, label := siProvEye, i18n.T("common.showSecret", "Show")
	if *show {
		icon, label = siProvEyeOff, i18n.T("common.hideSecret", "Hide")
	}
	if provIconBtn(c.Key("reveal"), p, icon, 13, label, "", false, false, h, h).Clicked() {
		*show = !*show
	}
}

// ux23Mask masks in unless show.
func ux23Mask(in ui.Element, show bool) ui.Element {
	if !show {
		in.Password()
	}
	return in
}
