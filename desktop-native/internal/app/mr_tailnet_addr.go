package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mrTailnetAddrPath is the tailnet addresses typed by hand, which the server
// offers the phone and other computers ahead of the ones it finds
// (server-go mobilerelay.ManualTailnetHosts). Tailscale run in user space by
// a proxy app (Loon, Surge) has no adapter the server can find (Discord:
// Wakkana).
const mrTailnetAddrPath = "network.tailnetAddress"

// mrTailnetAddrField is Remote Access → Advanced → Tailscale address.
func (a *App) mrTailnetAddrField(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	s := &a.sw
	ui.Column(c.Key("mr-tailnet-addr")).Gap(sgFieldY).Children(func() {
		sFieldLabel(c, p, T("settings.mobileRelay.tailnetAddress", "Tailscale address"))
		s.netSInput(c, p, mrTailnetAddrPath, T("settings.mobileRelay.tailnetAddressPlaceholder", "e.g. 100.101.7.3"), false, true)
		ui.Text(c, T("settings.mobileRelay.tailnetAddressHint", "Only needed when Tailscale runs inside a proxy app such as Loon or Surge, where Alma can't find it.")).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start)
	})
}
