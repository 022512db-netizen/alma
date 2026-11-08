package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa1DataDownload is a data: file card's Download button (ChatMessageCard:
// Button size="sm" variant="ghost" p-1 h-auto, a 16px DownloadIcon, title
// chat.downloadFile); the card itself takes no click.
func (a *App) fa1DataDownload(c *ui.Context, p *theme.Palette, name, url string) {
	label := i18n.T("chat.downloadFile", "Download file")
	b := ui.ButtonBase(c).Padding(3.25).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).Shrink(0)
	fg := p.Foreground
	if b.Hovered() {
		bg := p.Accent
		if p.Dark {
			bg = p.Accent.Alpha(0.5)
		}
		b.Background(bg)
		fg = p.AccentForeground
	}
	b.Transition(colorFade(hoverDuration))
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Children(func() { ui.Icon(c, apIDownload).Size(16, 16).TextColor(fg) })
	if b.Clicked() {
		if data, err := msgFetchImage(a.ctx, a.client, url, ""); err == nil {
			a.cvTeamLightboxDownload(&cvTeamLbImg{filename: name}, data)
		}
	}
}
