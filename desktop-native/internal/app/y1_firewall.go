package app

// y1: origin 2846501e (MobileRelaySettings WindowsFirewallHint): Windows
// Defender Firewall blocks the phone's LAN probe; one click adds the rule
// behind a UAC prompt. Linux keeps n1LanFirewallHint's command.

import (
	"errors"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func (a *App) y1LanFirewallHint(c *ui.Context, p *theme.Palette, fw *api.N1MobileRelayLanFirewall, refresh func()) {
	if fw == nil {
		return
	}
	if fw.Name != "windows" {
		n1LanFirewallHint(c, p, fw)
		return
	}
	st := &a.n1.mr
	// rounded-md border bg-muted/50 px-3 py-2 text-xs muted space-y-2
	ui.Column(c.Key("y1-winfw")).Gap(sgFieldY).Padding(sgFieldY, sgListItemPad).Radius(swCardRadius).Border(1, p.Border).Background(p.Muted.Alpha(0.5)).Children(func() {
		ui.Text(c, i18n.T("settings.mobileRelay.windowsFirewallHint",
			"Windows Firewall blocks TCP {{port}} on this network, so a phone on the same Wi-Fi goes through the relay. Allow it to connect directly (needs administrator approval):",
			"port", strconv.Itoa(fw.Port))).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start)
		var icon *ui.SVG
		if st.fwBusy {
			icon = siMobileRelayLoaderCircle
		}
		ui.Row(c).Children(func() {
			if g5Button(c.Key("y1-winfw-allow"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 6, spin: st.fwBusy, disabled: st.fwBusy},
				i18n.T("settings.mobileRelay.windowsFirewallAllow", "Allow in Windows Firewall")).Clicked() && !st.fwBusy {
				a.y1AllowFirewall(refresh)
			}
		})
		if st.fwErr != "" {
			ui.Text(c, st.fwErr).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).TextAlign(ui.Start).Selectable()
		}
	})
}

func (a *App) y1AllowFirewall(refresh func()) {
	st := &a.n1.mr
	if a.client == nil {
		return
	}
	st.fwBusy, st.fwErr = true, ""
	client := a.client
	go func() {
		blocked, err := client.Y1AllowLanThroughFirewall(a.ctx)
		a.update(func() {
			st.fwBusy = false
			switch {
			case err != nil:
				msg := err.Error()
				var ae *api.Error
				if errors.As(err, &ae) && ae.Message != "" {
					msg = ae.Message
				}
				if msg != "cancelled" {
					st.fwErr = msg
				}
				return
			case blocked:
				st.fwErr = i18n.T("settings.mobileRelay.windowsFirewallStillBlocked",
					"The rule was added, but Windows still blocks the port. Check other firewall software.")
			}
			if refresh != nil {
				refresh()
			}
		})
	}()
}
