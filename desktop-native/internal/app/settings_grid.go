package app

import (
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
	sgTitleGap = 8  // a section title → its card
	sgCardPadX = 16 // a card's edge → its text and controls, both sides
	sgCardPadY = 12 // a card's edge → its first and last line
	sgRadius   = 10 // a card's corners (and a row's hover fill)
	sgRule     = 1  // a card's border and the hairline between its rows

	sgRowH    = 44 // a row's least height (a title beside its control)
	sgRowPadY = 7  // a row's top and bottom: (sgRowH - swControlH) / 2, rounded down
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
)

// sgCardBG is a settings card's fill.
func sgCardBG(p *theme.Palette) ui.Color {
	if !p.Dark {
		return ui.Hex("#f8fafc") // :root:not(.dark) .settings-shell { --card }
	}
	return p.Card
}

// sgCardBox is a settings card's frame: fill, border, corners and shadow,
// no padding and no gap. Every card on a settings page is this box.
func sgCardBox(c *ui.Context, p *theme.Palette) ui.Element {
	return sgMark(sgProbeCard, w3Etched(ui.Column(c).Radius(sgRadius).Border(sgRule, p.Border).Background(sgCardBG(p)).
		Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)))) // w3_retro.go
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

// sgSectionTitle is a section's title: 13px semibold, sgRule+sgCardPadX
// in, so it starts where the card's text does.
func sgSectionTitle(c *ui.Context, p *theme.Palette, title string) ui.Element {
	return ui.Text(c, title).Padding(0, sgRule+sgCardPadX).FontSize(13).FontWeight(600).LineHeight(1.5).TextColor(p.Foreground).
		TextAlign(ui.Start)
}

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
