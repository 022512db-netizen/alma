package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// More of the settings grid (settings_grid.go), named for what the
// Providers, Channels and Memory pages lay out: lists inside a card,
// popovers, empty states and the providers split view.
const (
	sgHintY        = 4   // a field → the hint under it; small text stacked tight; a chip's inner gap
	sgMenuGap      = 4   // a popover → the trigger it hangs from
	sgMenuItemPadX = 6   // a menu item's sides
	sgMenuItemPadY = 4   // a menu item's top and bottom
	sgMenuTrailX   = 26  // a menu item's right side, room for its check mark
	sgListGap      = 10  // one item of a list inside a card → the next
	sgIndentX      = 24  // an option nested under a checkbox: the box and its gap
	sgEmptyPadY    = 24  // an empty or loading state's top and bottom
	sgSearchInsetX = 32  // a search input's left side, room for its icon
	sgScrollGutter = 10  // a scrolling card body's right side, room for the scroll bar
	sgSplitListW   = 208 // the providers list beside the provider's card
	sgHeadMinW     = 180 // a card header's title before its buttons wrap below it

	// sgChromeH is what the window spends above a settings page's scroll
	// area (the section header and the window's top), so a page that fills
	// the window's height (Providers) knows its own.
	sgChromeH = 49.75 + 56.25
)

// sgHead is a card's heading: its title over its description, sgTextY
// apart, as one piece of the card's stack.
func sgHead(c *ui.Context, p *theme.Palette, title, desc string) ui.Element {
	return ui.Column(c).Gap(sgTextY).Children(func() {
		sH3(c, p, title, 0)
		if desc != "" {
			sDesc(c, p, desc, 0)
		}
	})
}
