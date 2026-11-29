package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// More of the settings grid (settings_grid.go): the steps the General,
// Agents, Chat, Prompts, Git, Image Generation, Token Savings and Projects
// pages need beyond the shared ones. They are named here, like the rest of
// the grid, so a page never writes a spacing number of its own.
const (
	sgTight     = 4  // the tightest step: an icon beside a small label, a hint under a title, a tag's sides
	sgHintY     = 6  // a field → the hint under it
	sgFieldsY   = 16 // one labelled field → the next, inside a card (a form's fields)
	sgEmptyPadY = 24 // an empty or loading state's top and bottom, inside its card
	sgLoadingH  = 208
	sgCellPadX  = 12 // a table cell → the next column
	sgCellPadY  = 6  // a table row's top and bottom
	sgTagRadius = 4  // a tag's, a bar's corners
	sgPill      = 999
	sgDot       = 8 // a status dot
	sgDotSm     = 6 // a small status dot
	sgSelected  = 2 // a choice's border when it can be selected (an app icon)

	sgButtonPadX     = 10 // a small button's sides
	sgButtonIconPadX = 8  // a small button's sides when it leads with an icon
	sgCheckBadge     = 16 // the check on a selected choice's corner

	sgRtkGaugeLift = 39 // the gauge's figure, raised into its arc
)

// sgRowsCard is a card whose header (a title and its description) sits
// over rows drawn with sRowOf, ruled like an sGroup's: the header is
// sgCardPadX in, like the rows' text, and a hairline parts it from them.
func sgRowsCard(c *ui.Context, p *theme.Palette, head, rows func()) ui.Element {
	return sgCardBox(c, p).Children(func() {
		prev, n := sGroupRows, 0
		if head != nil {
			ui.Column(c).Padding(sgPadY(), sgCardPadX, sgRowPadY, sgCardPadX).Gap(sgTight).Children(head)
			n = 1
		}
		sGroupRows = &n
		rows()
		sGroupRows = prev
	})
}
