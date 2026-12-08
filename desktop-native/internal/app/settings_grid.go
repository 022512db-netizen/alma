package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The settings grid: every gap a Settings page is laid out by. Pages and
// their kits use these names, never a number of their own, so every card
// on every page starts on one line, ends on one line, and sits the same
// distance from the next.
//
//	┌ content area ────────────────────────────────────────────┐
//	│ ← sgPagePadX →┌ card ─────────────────────┐← sgPagePadX → │
//	│               │← sgCardPadX  text  ctrl sgCardPadX →│     │
//	│               ├──── sgRule (edge to edge) ──────────┤     │
//	│               │ row: sgRowH tall at least           │     │
//	│               └─────────────────────────────────────┘     │
//	│                 ↕ sgCardGap                               │
//	│               Section title  ↕ sgTitleGap                 │
//	│               ┌ card ───────────────────────────────┐     │
//
// The page column is at most sgPageMaxW wide and centred in the content
// area, so a wide window does not stretch the rows past reading width;
// below that every page is as wide as the window lets it be.
const (
	sgPagePadX   = 20  // content area's sides → the cards' outer edges
	sgPagePadY   = 20  // content area's top → the first card; last card → bottom
	sgPageMaxW   = 880 // the page column's widest (cards' outer width)
	sgHeaderPadY = 13  // the section header's top and bottom (its title is swTitleLH tall)

	sgCardGap  = 16 // one card, section or page-level block → the next
	sgTitleGap = 6  // a section title → its card
	sgCardPadX = 14 // a card's edge → its text and controls, both sides: Magpie's .row.pref
	sgCardPadY = 12 // a card's edge → its first and last line
	sgRadius   = 12 // a card's corners (and a row's hover fill): Magpie's .list
	sgRule     = 1  // a card's border and the hairline between its rows

	sgRowH    = 48 // a row's least height (a title beside its control): Magpie's .row
	sgRowPadY = 8  // a row's top and bottom (Magpie's .row.pref)
	sgRowGapX = 20 // a row's title → its control
	sgStackY  = 12 // between pieces stacked inside a card or a row (a field below a title)
	sgFieldY  = 8  // a field's label → the field
	sgInlineX = 8  // controls side by side (buttons in a footer, chips)
	sgTextY   = 2  // a title → its one-line description
	sgIconX   = 6  // an icon → its label
	sgBadgeX  = 6  // a title → the badge after it

	// Pieces inside controls, so a kit or a page names them too.
	sgChipPadX    = 8 // a chip's / badge's sides
	sgChipPadY    = 2 // a chip's / badge's top and bottom
	sgInputPadX   = 10
	sgDialogPad   = 20    // a dialog's sides, top and bottom
	sgDialogGap   = 16    // between a dialog's header, body and footer
	sgListItemPad = 10    // a list item's sides inside a list card (a provider, an MCP server)
	sgButtonX     = 12    // a button's sides
	sgButtonSmX   = 10    // a small button's sides
	sgCheckBox    = 13    // a checkbox's square
	sgCheckX      = 10    // a checkbox or radio → its caption (a hint under it starts there too)
	sgSwitchInset = 1.625 // a switch's thumb inside its track: (19.5 - 16.25) / 2
	sgMenuOffset  = 7     // a select's list below its trigger (sideOffset 4 + translate-y-1)
	sgMenuCheckX  = 26    // a menu item's right side: room for its check mark
)

// The step scale for the insides of controls, popovers, menus, dialogs
// and previews (a chip's sides, a menu's items): every small inset there
// is one of these, never a number of its own.
const (
	sgStep2  = 2
	sgStep4  = 4
	sgStep6  = 6
	sgStep8  = 8
	sgStep10 = 10
	sgStep12 = 12
	sgStep16 = 16
	sgStep20 = 20
	sgStep24 = 24
)

// sgCardBG is a settings card's fill: Magpie's .list, --card (white in
// the light look) on the window's --bg.
func sgCardBG(p *theme.Palette) ui.Color {
	return p.Card
}

// sgCardBox is a settings card's frame: fill, border, corners and shadow,
// no padding and no gap. Every card on a settings page is this box.
func sgCardBox(c *ui.Context, p *theme.Palette) ui.Element {
	return sgMark(sgProbeCard, w3Etched(ui.Column(c).Radius(sgRadius).Border(sgRule, p.Border).Background(sgCardBG(p)))) // w3_retro.go
}

// sgCard is a card holding free-form content: sgCardPadX in from its
// sides, sgCardPadY from its top and bottom (the density's, sgPadY), its
// pieces sgStackY apart.
func sgCard(c *ui.Context, p *theme.Palette, fn func()) ui.Element {
	return sgCardBox(c, p).Padding(sgPadY(), sgCardPadX).Gap(sgStackY).Children(fn)
}

// sgPage is a page's root column, inside the content area's sgPagePadX:
// at most sgPageMaxW wide and centred, its cards and sections sgCardGap
// apart.
func sgPage(c *ui.Context, fn func()) ui.Element {
	return sgMark(sgProbePage, ui.Column(c).WidthPercent(100).MaxWidth(sgPageMaxW).AlignSelf(ui.Center).Gap(sgCardGap)).Children(fn)
}

// sgStack is a run of cards or sections inside a page, sgCardGap apart:
// a part of a page drawn by its own function.
func sgStack(c *ui.Context, fn func()) ui.Element {
	return ui.Column(c).Gap(sgCardGap).Children(fn)
}

// sgSection is a title over the card (or block) fn draws, sgTitleGap
// apart; the title is in line with the card's text.
func sgSection(c *ui.Context, p *theme.Palette, title string, fn func()) ui.Element {
	return sgMark(sgProbeSection, ui.Column(c).Gap(sgTitleGap)).Children(func() {
		if title != "" {
			sgSectionTitle(c, p, title)
		}
		fn()
	})
}

// sgSectionTitle is a section's title: Magpie's .row-head .label, 11px
// semibold capitals spaced .05em in --muted, sitting just inside the
// card's edge, a quiet caption over the card rather than a heading.
func sgSectionTitle(c *ui.Context, p *theme.Palette, title string) ui.Element {
	return ui.Text(c, strings.ToUpper(title)).Padding(sgTitlePadY, sgTitlePadX, 0, sgTitlePadX).FontSize(11).FontWeight(600).
		LetterSpacing(.05 * 11).LineHeight(1.4).TextColor(p.MutedForeground).TextAlign(ui.Start)
}

// A section title's insets: Magpie's .label sits 2px in from the card's
// edge, low in its 26px .row-head, so it reads as the card's caption.
const (
	sgTitlePadX = 2
	sgTitlePadY = 6
)

// sgBlock is page-level content that is not a card (a list, a table, a
// chart, a full-width button): it spans the page column, the cards'
// outer edges, and is sgCardGap from what is above and below it.
func sgBlock(c *ui.Context, fn func()) ui.Element {
	return sgMark(sgProbeBlock, ui.Column(c).AlignSelf(ui.Stretch)).Children(fn)
}

// sgInset is content in line with the cards' text but outside a card
// (a hint under a card, a toolbar over a list): sgRule+sgCardPadX in on
// both sides.
func sgInset(c *ui.Context, fn func()) ui.Element {
	return sgMark(sgProbeBlock, ui.Column(c).Padding(0, sgRule+sgCardPadX)).Children(fn)
}

// sgRuleLine is the hairline between a card's rows, edge to edge.
func sgRuleLine(c *ui.Context, p *theme.Palette) ui.Element {
	return ui.Box(c).Height(sgRule).Shrink(0).Background(p.Border.Alpha(0.6))
}

// sgPadY is a card's top and bottom at the UI density (ui.density):
// compact sgCardPadY, more for comfortable and spacious. The sides stay
// sgCardPadX at every density, so the edges line up whatever it is.
func sgPadY() float32 {
	switch d, _ := polDensity.Load().(string); d {
	case "comfortable":
		return sgCardPadY * 1.25
	case "spacious":
		return sgCardPadY * 1.5
	}
	return sgCardPadY
}

// The pieces of particular pages: forms, lists, tables, menus, tabs,
// notices and empty states. Every page that draws one uses its name here.
const (
	// Forms and text.
	sgTight        = 4                                   // the tightest step: an icon beside a small label, small text stacked tight, a tag's sides
	sgHintY        = 6                                   // a field → the hint under it
	sgFieldsY      = 16                                  // one labelled field → the next, inside a card (a form's fields)
	sgFieldX       = 12                                  // fields side by side in a card (the Activity Recorder's number fields)
	sgInputPadY    = 3                                   // a text field's top and bottom (its height is swControlH)
	sgInputIcon    = 16                                  // a leading icon in an input
	sgInputIconPad = sgInputPadX + sgInputIcon + sgIconX // an input's text start after its leading icon
	sgSearchInsetX = 32                                  // a search input's left side, room for its icon
	sgAreaH        = 52                                  // a multi-line text field's least height
	sgAreaPadY     = 6                                   // its top and bottom (its sides are sgInputPadX)
	sgIndentX      = 24                                  // an option nested under a checkbox: the box and its gap
	sgNudgeY       = 2                                   // an icon dropped to sit on its text's first line
	sgStepTitleY   = 1                                   // a numbered step's title dropped to centre on its 20pt number
	sgDialogTextY  = 6                                   // a dialog's title → its description

	// An indented sub-form under the option that opens it (a proxy's
	// fields under Enable Proxy): a rule sgSubformX in from the card's
	// text, the fields sgSubformPadX past the rule.
	sgSubformX    = 6
	sgSubformRule = 2
	sgSubformPadX = 12

	// Lists and tables.
	sgListGap      = 8   // one item card of a list on the page → the next (an MCP server, a skill, a plugin, a hook, a task)
	sgCardListGap  = 10  // one item of a list inside a card → the next
	sgCellPadX     = 12  // a table cell → the next column
	sgCellPadY     = 6   // a table row's top and bottom
	sgScrollGutter = 10  // a scrolling card body's right side, room for the scroll bar
	sgSplitListW   = 208 // the providers list beside the provider's card
	sgHeadMinW     = 180 // a card header's title before its buttons wrap below it
	sgCheckBadge   = 16  // the check on a selected choice's corner
	sgSelected     = 2   // a choice's border when it can be selected (an app icon)

	// Empty and loading states.
	sgEmptyPadY     = 24  // an empty or loading state's top and bottom, inside a card
	sgEmptyPageY    = 40  // a page-wide empty, loading or error state's top and bottom
	sgEmptyIconY    = 12  // an empty state's icon → its text
	sgEmptyTextY    = 6   // an empty state's text → the line under it
	sgLoadingH      = 208 // a card still loading its rows
	sgSupportEmptyH = 168 // the support chat's empty state
	sgPreviewMinH   = 78  // the support export preview's least height

	// Popovers and menus.
	sgMenuGap      = 4 // a popover → the trigger it hangs from
	sgMenuItemPadX = 6 // a menu item's sides
	sgMenuItemPadY = 4 // a menu item's top and bottom

	// Chips, tags, dots and code.
	sgChipGap    = 4 // chips and tags side by side (and their wrapped rows)
	sgChipIconX  = 4 // a chip's icon → its label
	sgTagRadius  = 4 // a tag's, a bar's corners
	sgPill       = 999
	sgDot        = 8 // a status dot
	sgDotSm      = 6 // a small status dot
	sgCodePadX   = 6 // an inline code box's sides (a server's command, a path, an event key)
	sgCodePadY   = 3 // its top and bottom
	sgCodeRadius = 4 // its corners

	// Tab strips.
	sgTabsPad    = 3  // a tab strip's inset around its tabs
	sgTabsRadius = 7  // a tab strip's corners
	sgTabPadX    = 10 // a tab's sides
	sgTabPadY    = 5  // a tab's top and bottom
	sgTabRadius  = 4  // a tab's corners: sgTabsRadius - sgTabsPad

	// Boxes inside a card.
	sgNotePad    = 10 // a notice inside or under a card (an error, a hint): its padding
	sgNoteRadius = 6  // its corners
	sgNoteIconY  = 2  // its icon's drop, so the icon sits on the first line
	sgNestPad    = 10 // a box nested in a card (a hook's rule, an expanded detail): its padding
	sgNestGap    = 8  // the pieces inside it
	sgNestRadius = 6  // its corners
	sgTilePad    = 8  // a small bordered tile in a card (a stat, a permission, a session)
	sgSwatchGap  = 10 // the theme tiles of the Color Scheme grid
	sgSwatchPad  = 10 // a theme tile's inside
	sgSwatchY    = 6  // the lines of a theme tile

	// Small buttons.
	sgButtonIconPadX = 8  // a small button's sides when it leads with an icon
	sgTinyBtn        = 20 // a text-xs ghost button's height (View Content, the trash can)
	sgTinyPad        = 8  // its sides
	sgIconBtn        = 23 // a card's icon-only button (a plugin's or a hook's trash can)

	// Charts and gauges.
	sgBarGap       = 1   // the bars of a chart
	sgHalf         = 0.5 // a heatmap cell's nudge onto the pixel grid
	sgRtkGaugeLift = 39  // the Token Savings gauge's figure, raised into its arc

	// sgChromeH is what the window spends above a settings page's scroll
	// area, the section header, until a frame has measured it (pageTop):
	// a page that fills the window's height (Providers) knows its own.
	sgChromeH = 2*sgHeaderPadY + swTitleLH
)

// ---- pieces ----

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

// sgIconHead is a card's header: its icon and title, the description under
// them sgFieldY apart.
func sgIconHead(c *ui.Context, p *theme.Palette, icon *ui.SVG, title, desc string) ui.Element {
	return ui.Column(c).Gap(sgFieldY).Children(func() {
		g5Hdr(c, p, icon, title, sgInlineX)
		if desc != "" {
			sDesc(c, p, desc, 0)
		}
	})
}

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
// centred column sgEmptyPageY from what is above and below it.
func sgEmpty(c *ui.Context, fn func()) ui.Element {
	return sgBlock(c, func() {
		ui.Column(c).AlignItems(ui.Center).Padding(sgEmptyPageY, 0).Children(fn)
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

// ---- probe ----

// What the layout tests measure: each card, page-level block and page
// root drawn in a frame, when sgProbe is set.
const (
	sgProbeCard    = iota // a card's frame
	sgProbeBlock          // page-level content that is not a card
	sgProbePage           // the page column
	sgProbeSection        // a section: its title over its card
	sgProbeRowText        // a row's title column
	sgProbeRowCtl         // a row's controls
)

type sgProbed struct {
	kind int
	r    ui.Rect // the element's box in the frame before (a settled page's)
}

// sgProbe collects what sgMark marks while it is non-nil (tests only).
var sgProbe *[]sgProbed

// sgMark records e for the layout tests and returns it.
func sgMark(kind int, e ui.Element) ui.Element {
	if sgProbe != nil {
		*sgProbe = append(*sgProbe, sgProbed{kind, e.Bounds()})
	}
	return e
}
