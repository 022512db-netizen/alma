package app

// A chat row's hover buttons (Discord: xiaoyumuxi): Archive and Delete at
// the row's end in the place of its time, as Alma's thread rows have them.
// They do what the row menu's Archive and Delete… do; Delete still asks
// first, with its "Also delete the session" box.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsRowActsShown: the buttons stand in for a settled row's time (or its
// done dot) while it is hovered; a working or waiting row keeps its status,
// as Alma's running thread keeps its spinner.
func (a *App) hdsRowActsShown(sel hdsSel, cv herdr.Conversation, hov, inSplit bool, acc string) bool {
	if !hov || inSplit || a.hds.drag != nil || sel.Host == nil || !sel.State.CanArchive || cv.Pane.ID == "" || a.hds.deleting[cv.Pane.ID] {
		return false
	}
	return acc == "time" || acc == string(herdr.StatusDone)
}

// hdsRowActions draws the buttons and reports a click, so the row under
// them does not open.
func (a *App) hdsRowActions(c *ui.Context, p *theme.Palette, sel hdsSel, cv herdr.Conversation) (clicked bool) {
	ui.Row(c.Key("row-acts")).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
		if pane := hdsArchivablePane(sel.State.Snapshot, cv.Tab.ID); pane != "" {
			lbl := i18n.T("herdr.menu.archive", "Archive")
			b := ui.ButtonBase(c.Key("hdsArchive")).Size(22, 22).Radius(radiusMd).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Label(lbl).Tooltip(lbl)
			mpFadePresence(b, rowDuration)
			col := p.MutedForeground.Alpha(0.4)
			if b.Hovered() {
				col = p.Foreground.Alpha(0.75)
			}
			col = fadeColor(b, mpDelFgKey{}, col, rowDuration)
			b.Children(func() { ui.Icon(c, sbIArchive).Size(13, 13).TextColor(col) })
			if b.Clicked() {
				clicked = true
				a.hdsArchivePane(sel, pane)
			}
		}
		lbl := i18n.T("common.delete", "Delete")
		b := ui.ButtonBase(c.Key("hdsDel")).Height(22).Radius(radiusMd).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).PaddingX(3.25).Label(lbl).Tooltip(lbl)
		mpFadePresence(b, rowDuration)
		col := p.MutedForeground.Alpha(0.4)
		if b.Hovered() {
			col = p.Destructive.Alpha(0.75)
		}
		col = fadeColor(b, mpDelFgKey{}, col, rowDuration)
		b.Children(func() { ui.Icon(c, luCircleX).Size(14, 14).TextColor(col) })
		if b.Clicked() {
			clicked = true
			a.hdsAsk(&hdsPending{kind: "deleteChat", tab: cv.Tab, pane: cv.Pane})
		}
	})
	return clicked
}
