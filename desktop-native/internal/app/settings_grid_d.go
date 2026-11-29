package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The settings grid's (settings_grid.go) names for the pieces the Speech,
// Read Aloud, People, Web Search, Chrome Relay, Remote Access, Team and
// Personal agent pages draw themselves.
const (
	sgDEmptyY = 2 * sgStackY // an empty or loading list's message, above and below
	// sgDInputIconPad is an input's text start after a leading 16px icon.
	sgDInputIconPad = sgInputPadX + sgDIcon + sgIconX
	sgDIcon         = 16 // a leading icon in an input
)

// sgDHead is a card's header: its icon and title, the description under
// them sgFieldY apart.
func sgDHead(c *ui.Context, p *theme.Palette, icon *ui.SVG, title, desc string) ui.Element {
	return ui.Column(c).Gap(sgFieldY).Children(func() {
		g5Hdr(c, p, icon, title, sgInlineX)
		if desc != "" {
			sDesc(c, p, desc, 0)
		}
	})
}
