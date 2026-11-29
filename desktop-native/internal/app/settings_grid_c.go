package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The settings grid (settings_grid.go) for the pages that are lists of
// things: MCP servers, skills, plugins, hooks, scheduled tasks, and the
// Activity Recorder, Computer Use and Appshots pages. Their lists, toolbars,
// tab strips, empty states and the small boxes inside their cards are laid
// out by these names, so the pages agree with each other and with the
// rest of Settings.
const (
	sgListGap = 8 // one item card of a list → the next (an MCP server, a skill, a plugin, a hook, a task)

	sgEmptyPadY  = 40 // an empty, loading or error state's top and bottom
	sgEmptyIconY = 12 // an empty state's icon → its text
	sgEmptyTextY = 6  // an empty state's text → the line under it

	sgInputPadY = 3 // a text field's top and bottom (its height is swControlH)

	sgChipGap   = 4 // chips and tags side by side (and their wrapped rows)
	sgChipIconX = 4 // a chip's icon → its label

	sgTabsPad    = 3  // a tab strip's inset around its tabs
	sgTabsRadius = 7  // a tab strip's corners
	sgTabPadX    = 10 // a tab's sides
	sgTabPadY    = 5  // a tab's top and bottom
	sgTabRadius  = 4  // a tab's corners: sgTabsRadius - sgTabsPad

	sgCodePadX   = 6 // an inline code box's sides (a server's command, a path, an event key)
	sgCodePadY   = 3 // its top and bottom
	sgCodeRadius = 4 // its corners

	sgNotePad    = 10 // a notice inside or under a card (an error, a hint): its padding
	sgNoteRadius = 6  // its corners
	sgNoteIconY  = 2  // its icon's drop, so the icon sits on the first line

	sgNestPad    = 10 // a box nested in a card (a hook's rule, an expanded detail): its padding
	sgNestGap    = 8  // the pieces inside it
	sgNestRadius = 6  // its corners

	sgTinyBtn  = 20 // a text-xs ghost button's height (View Content, the trash can)
	sgTinyPad  = 8  // its sides
	sgIconBtn  = 23 // a card's icon-only button (a plugin's or a hook's trash can)
	sgTilePad  = 8  // a small bordered tile in a card (a stat, a permission, a session)
	sgFieldX   = 12 // fields side by side in a card (the Activity Recorder's number fields)
	sgAreaH    = 52 // a multi-line text field's least height
	sgAreaPadY = 6  // its top and bottom (its sides are sgInputPadX)
)

// sgList is a page-level list of item cards, sgListGap apart: one block
// spanning the page column.
func sgList(c *ui.Context, fn func()) ui.Element {
	return sgBlock(c, fn).Gap(sgListGap)
}

// sgFillList is a list that fills the rest of a window-sized page and
// scrolls in place under the page's pinned controls (the plugins lists):
// one block spanning the page column, its scroll inside it.
func sgFillList(c *ui.Context, key string, fn func()) ui.Element {
	return sgBlock(c, func() {
		ui.Scroll(c.Key(key)).Grow(1).MinHeight(0).Children(fn)
	}).Grow(1).MinHeight(0)
}

// sgToolbar is a page-level row of controls (a search field, a select,
// buttons) spanning the page column: its first control starts on the
// cards' left edge and its last ends on their right edge. It returns the
// row, so a caller can justify it.
func sgToolbar(c *ui.Context, fn func()) ui.Element {
	var row ui.Element
	sgBlock(c, func() {
		row = ui.Row(c).AlignItems(ui.Center).Gap(sgInlineX).Children(fn)
	})
	return row
}

// sgEmpty is an empty, loading or error state on the page column: a
// centred column sgEmptyPadY from what is above and below it.
func sgEmpty(c *ui.Context, fn func()) ui.Element {
	return sgBlock(c, func() {
		ui.Column(c).AlignItems(ui.Center).Padding(sgEmptyPadY, 0).Children(fn)
	})
}

// sgSpinner is a page (or a list) still loading: the spinner, size big,
// in an sgEmpty.
func sgSpinner(c *ui.Context, p *theme.Palette, size float32) ui.Element {
	return sgEmpty(c, func() {
		ic := ui.Icon(c, siLoaderCircle).Size(size, size).TextColor(p.MutedForeground)
		g4Spin(ic, ic)
	})
}

// sgEmptyIcon is an empty state's faded icon, sgEmptyIconY over its text.
func sgEmptyIcon(c *ui.Context, p *theme.Palette, icon *ui.SVG, size float32) ui.Element {
	return ui.Icon(c, icon).Size(size, size).TextColor(p.MutedForeground).Opacity(0.5).Margin(0, 0, sgEmptyIconY, 0)
}

// sgGroupHead is the heading of a group in a list (the skills of one
// source, the plugins of one kind): an icon, its label and a count, in
// line with the cards' text.
func sgGroupHead(c *ui.Context, fn func()) ui.Element {
	return ui.Row(c).Padding(0, sgRule+sgCardPadX).Gap(sgIconX).AlignItems(ui.Center).Children(fn)
}

// sgListGroup is a group in a list: its heading over its cards, sgTitleGap
// under the heading and sgListGap between the cards.
func sgListGroup(c *ui.Context, head, fn func()) ui.Element {
	return sgMark(sgProbeSection, ui.Column(c).Gap(sgTitleGap)).Children(func() {
		sgGroupHead(c, head)
		ui.Column(c).Gap(sgListGap).Children(fn)
	})
}

// sgTabs is a tab strip (Radix TabsList): the muted box, sgTabsPad round
// its tabs.
func sgTabs(c *ui.Context, p *theme.Palette) ui.Element {
	return ui.Row(c).Padding(sgTabsPad).Radius(sgTabsRadius).Background(p.Muted).AlignItems(ui.Center)
}

// sgNote is a notice box (an error, a hint): an icon beside its text,
// sgNotePad inside its border.
func sgNote(c *ui.Context, border, bg ui.Color) ui.Element {
	return ui.Row(c).Padding(sgNotePad).Radius(sgNoteRadius).Border(sgRule, border).Background(bg).Gap(sgIconX).AlignItems(ui.Start)
}

// sgRowFree is a row of the group (sGroup) being drawn whose title column
// is free-form (left: a title, its hints, an error) beside its control
// (right): sRow's padding, height, hairline and probes.
func sgRowFree(c *ui.Context, p *theme.Palette, left, right func()) ui.Element {
	sgRowRule(c, p)
	return ui.Column(c).Padding(sgRowPadY, sgCardPadX).Justify(ui.Center).MinHeight(sgRowH).Children(func() {
		ui.Row(c).Gap(sgRowGapX).AlignItems(ui.Center).Justify(ui.SpaceBetween).MinHeight(swControlH).Children(func() {
			sgMark(sgProbeRowText, ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(sgTextY)).Children(left)
			sgMark(sgProbeRowCtl, ui.Row(c).Shrink(0).Gap(sgIconX).AlignItems(ui.Center).Justify(ui.End)).Children(right)
		})
	})
}

// sgCardHead is an item card's head: its title column (grown) beside
// its controls (right), sgRowGapX apart.
func sgCardHead(c *ui.Context, left, right func()) ui.Element {
	return ui.Row(c).AlignItems(ui.Start).Justify(ui.SpaceBetween).Gap(sgRowGapX).Children(func() {
		ui.Column(c).Gap(sgTextY).Grow(1).Shrink(1).MinWidth(0).Children(left)
		if right != nil {
			ui.Row(c).Gap(sgInlineX).AlignItems(ui.Center).Shrink(0).Children(right)
		}
	})
}
