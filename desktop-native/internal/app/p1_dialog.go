package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// p1: origin's ui/dialog.tsx (every herdr dialog: annotate, subagent,
// pane screen) had no close button; these have one at the header's end.
// DialogHeader is px-5 pt-5 pb-3 (the
// annotate dialog widens it to px-6); DialogTitle is text-base (13px)
// font-medium leading-none text-gray-700 / dark:text-gray-200.
// Escape and a backdrop click still close it.

// p1HdcDialogHead draws the header row for hdcDialog's key.
func p1HdcDialogHead(c *ui.Context, p *theme.Palette, key, title string, onClose func()) {
	padX := float32(16.25)
	if key == "e1-anno" || key == "hdc-subagent" || strings.HasPrefix(key, "hdc-subagent:") {
		padX = 19.5
	}
	fg := ui.Hex("#364153")
	if p.Dark {
		fg = ui.Hex("#e5e7eb")
	}
	ui.Row(c.Key("head")).FillWidth().Shrink(0).AlignItems(ui.Center).Padding(16.25, padX, 9.75, padX).Children(func() {
		ui.Text(c, title).FontSize(textBody).FontWeight(500).LineHeight(1).TextColor(fg).Grow(1).MinWidth(0).
			TextAlign(ui.Start).SingleLine().Ellipsis("…")
		// A way out that shows: Esc and a click outside also close it, but a
		// dialog over the whole chat read as one with no way back (Discord:
		// earthchen).
		if onClose != nil && (ghostIcon{w: 19.5, radius: radiusMd, icon: 11.375, fg: p.MutedForeground, hoverFg: p.Foreground}).
			build(c.Key("close"), p, hdciX, i18n.T("common.close", "Close")).Margin(-3.25, -3.25, -3.25, 6.5).Clicked() {
			onClose()
		}
	})
}

// p1HdcBarWrapMargin gives the bar's wrap ChatView.tsx's -mx-2 -mt-2 only
// while there is a bar (the motion.div is mounted only then): the -mt-2
// kept on a closed bar pulled the composer 6.5 DIPs up over the scroller,
// so a chat at its end stood 6.5 DIPs lower than Electron's (d2 history).
func p1HdcBarWrapMargin(wrap ui.Element) {
	top := float32(-6.5)
	if wrap.LayoutBounds().H <= 0 {
		top = 0
	}
	wrap.Margin(top, -6.5, 0, -6.5)
}
