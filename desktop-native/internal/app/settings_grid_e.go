package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// More of the settings grid (settings_grid.go), for the User Interface,
// Color Scheme, Network, Keyboard Shortcuts, Secrets, Data, Permissions,
// Usage and About pages: the pieces inside their cards the shared grid
// has no name for yet.
const (
	// An indented sub-form under the option that opens it (a proxy's
	// fields under Enable Proxy): a rule sgEIndentX in from the card's
	// text, the fields sgEIndentPadX past the rule.
	sgEIndentX    = 6
	sgEIndentRule = 2
	sgEIndentPadX = 12

	sgEControlX = 10 // a checkbox, radio or key cap → its label
	sgETight    = 4  // pieces of one small control (an icon in a chip, swatches)
	sgENudgeY   = 2  // an icon dropped to sit on its text's first line

	sgETileGap  = 10  // tiles of a grid inside a card (themes)
	sgETilePad  = 10  // a tile's inside
	sgETileY    = 6   // the lines of a tile
	sgEBadgeY   = 16  // room above a tile's swatches for the badge over them
	sgEEmptyY   = 26  // an empty state's top and bottom
	sgEEmptyLgY = 40  // a page-wide empty state's (no usage yet)
	sgEHeadY    = 6   // a dialog's or a card's title → its description
	sgEButtonX  = 12  // a button's sides
	sgEBarGap   = 1   // the bars of a chart
	sgEHalf     = 0.5 // a heatmap cell's nudge onto the pixel grid

	sgEMenuCheckX    = 26  // a menu item's right side: room for its check mark
	sgESupportEmptyH = 168 // the support chat's empty state
	sgEPreviewMinH   = 78  // the support export preview's least height
)

// The step scale for the insides of controls, popovers, dialogs and the
// theme editor's preview: every small inset there is one of these.
const (
	sgE2  = 2
	sgE4  = 4
	sgE6  = 6
	sgE8  = 8
	sgE10 = 10
	sgE12 = 12
	sgE16 = 16
	sgE20 = 20
)

// sgEHead is a card's heading: its title over a one-line description,
// sgTextY apart; the card's sgStackY puts its content below.
func sgEHead(c *ui.Context, p *theme.Palette, title, desc string) ui.Element {
	return ui.Column(c).Gap(sgTextY).Children(func() {
		sH3(c, p, title, 0)
		if desc != "" {
			sDesc(c, p, desc, 0)
		}
	})
}
