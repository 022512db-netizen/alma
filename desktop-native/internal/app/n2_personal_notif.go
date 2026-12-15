package app

import (
	"runtime"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// PersonalAgentSettings.tsx after origin 3c5d82f4: in the toggles card,
// between "Route new email" and "Let routed messages start work", the
// Telegram routing switch and (macOS & Linux) system notification routing
// with macOS's Full Disk Access notice, Linux's D-Bus status notice, the
// error line, and the per-app mute list.

// n2PersonalGOOS is runtime.GOOS for notification routing UI (overridden in tests).
var n2PersonalGOOS = runtime.GOOS

// n2PersonalNotifPlatform returns "darwin" or "linux" when desktop
// notification routing is supported on this platform (or by the connected
// server in webBuild), else "".
func n2PersonalNotifPlatform(notif *api.N2NotificationInfo) string {
	switch n2PersonalGOOS {
	case "darwin", "linux":
		return n2PersonalGOOS
	case "js":
		if notif != nil && (notif.Platform == "darwin" || notif.Platform == "linux") {
			return notif.Platform
		}
	}
	return ""
}

// n2Routing is { ...settings.routing, <patch> } as the TSX saves it.
func n2Routing(r api.D6Routing, patch func(m map[string]any)) map[string]any {
	muted := r.MutedApps
	if muted == nil {
		muted = []string{}
	}
	m := map[string]any{"email": r.Email, "autoHandle": r.AutoHandle, "telegram": r.Telegram,
		"notifications": r.Notifications, "mutedApps": muted}
	patch(m)
	return map[string]any{"routing": m}
}

// n2CheckNotifications is mutateOverview(await checkNotifications(), { revalidate: false }).
func (a *App) n2CheckNotifications(st *d6State) {
	client := a.client
	if client == nil {
		return
	}
	go func() {
		d, err := client.PersonalCheckNotifications(a.ctx)
		if err == nil && d != nil {
			a.update(func() { st.ov, st.ovErr = d, false })
		}
	}()
}

// n2SetRouteNotifications is setRouteNotifications: save, then (switching
// on) show at once whether Alma can read notifications.
func (a *App) n2SetRouteNotifications(st *d6State, r api.D6Routing, on bool) {
	client := a.client
	if client == nil {
		return
	}
	patch := n2Routing(r, func(m map[string]any) { m["notifications"] = on })
	go func() {
		d, err := client.UpdatePersonalSettings(a.ctx, patch)
		if err != nil {
			return
		}
		a.update(func() { st.ov, st.ovErr = d, false })
		if !on {
			return
		}
		if d2, err := client.PersonalCheckNotifications(a.ctx); err == nil && d2 != nil {
			a.update(func() { st.ov, st.ovErr = d2, false })
		}
	}()
}

// n2ToggleMuted is toggleMuted(bundleId, muted).
func (a *App) n2ToggleMuted(st *d6State, r api.D6Routing, bundleID string, muted bool) {
	rest := make([]string, 0, len(r.MutedApps)+1)
	for _, b := range r.MutedApps {
		if b != bundleID {
			rest = append(rest, b)
		}
	}
	if muted {
		rest = append(rest, bundleID)
	}
	a.d6Save(st, n2Routing(r, func(m map[string]any) { m["mutedApps"] = rest }))
}

// n2NotifApps: apps seen since Alma started, plus muted ones that haven't
// shown up yet (so they can be unmuted).
func n2NotifApps(notif *api.N2NotificationInfo, muted []string) []api.N2NotificationApp {
	var out []api.N2NotificationApp
	if notif != nil {
		for _, x := range notif.Apps {
			out = append(out, api.N2NotificationApp{BundleID: x.BundleID, App: x.App, Count: x.Count})
		}
	}
	for _, b := range muted {
		if notif != nil && slices.ContainsFunc(notif.Apps, func(x api.N2NotificationApp) bool { return x.BundleID == b }) {
			continue
		}
		out = append(out, api.N2NotificationApp{BundleID: b, App: b})
	}
	return out
}

// n2PersonalRouting draws the Telegram row and the desktop notifications block;
// it sits in the toggles card's space-y-4 column.
func (a *App) n2PersonalRouting(c *ui.Context, p *theme.Palette, st *d6State, ov *api.D6PersonalOverview) {
	T := i18n.T
	r := ov.Settings.Routing
	if d6SwitchRow(c.Key("n2-telegram"), p, T("settings.personal.routeTelegram", "Route Telegram messages through the main conversation"),
		T("settings.personal.routeTelegramHint", "Messages the Alma bot won’t answer itself: direct messages from others, and group replies or @-mentions for you."), r.Telegram) {
		a.d6Save(st, n2Routing(r, func(m map[string]any) { m["telegram"] = !r.Telegram }))
	}
	notif := ov.Notifications
	plat := n2PersonalNotifPlatform(notif)
	if plat == "" {
		return
	}
	status := ""
	if notif != nil {
		status = notif.Status
	}
	label := T("settings.personal.routeNotifications", "Route Mac notifications through the main conversation")
	hint := T("settings.personal.routeNotificationsHint", "Notifications from other apps, batched per app. Most are only noted; ones that need you are passed on.")
	if plat == "linux" {
		label = T("settings.personal.routeLinuxNotifications", "Route system notifications through the main chat")
		hint = T("settings.personal.routeLinuxNotificationsHint", "Desktop notifications from other apps via session D-Bus, batched per app. Most are only noted; ones that need you are passed on.")
	}
	// div.space-y-3
	ui.Column(c.Key("n2-notif")).Gap(sgStackY).Children(func() {
		if d6SwitchRow(c.Key("n2-notif-switch"), p, label, hint, r.Notifications) {
			a.n2SetRouteNotifications(st, r, !r.Notifications)
		}
		if !r.Notifications {
			return
		}
		if plat == "darwin" && status == "needs_access" {
			// flex items-center gap-3 rounded-md bg-muted/50 px-3 py-2
			ui.Row(c.Key("n2-notif-access")).AlignItems(ui.Center).Gap(sgInlineX).Radius(radiusMd).Background(p.Muted.Alpha(0.5)).Padding(sgFieldY, sgListItemPad).Children(func() {
				d6Xs(c, p, T("settings.personal.notificationsAccess", "Alma needs Full Disk Access to read notifications. Turn it on for Alma in System Settings, then check again.")).
					Grow(1).Basis(0).MinWidth(0)
				if d6SmButton(c.Key("n2-open-settings"), p, btnOutline, T("settings.personal.openSettings", "Open System Settings"), false).Shrink(0).Clicked() {
					// The server's open-access route uses Electron's shell; the
					// native app opens the pane itself.
					go openExternal(api.N2PersonalNotificationAccessURL)
				}
				if d6SmButton(c.Key("n2-check-again"), p, btnOutline, T("settings.personal.checkAgain", "Check again"), false).Shrink(0).Clicked() {
					a.n2CheckNotifications(st)
				}
			})
		}
		if plat == "linux" && status == "dbus_unavailable" {
			ui.Row(c.Key("n2-notif-dbus")).AlignItems(ui.Center).Gap(sgInlineX).Radius(radiusMd).Background(p.Muted.Alpha(0.5)).Padding(sgFieldY, sgListItemPad).Children(func() {
				d6Xs(c, p, T("settings.personal.notificationsDBusUnavailable", "Alma couldn’t connect to the desktop D-Bus session bus. Make sure a desktop notification session is running, then check again.")).
					Grow(1).Basis(0).MinWidth(0)
				if d6SmButton(c.Key("n2-check-again"), p, btnOutline, T("settings.personal.checkAgain", "Check again"), false).Shrink(0).Clicked() {
					a.n2CheckNotifications(st)
				}
			})
		}
		if status == "error" {
			ui.Text(c, T("settings.personal.notificationsError", "Alma couldn’t read notifications. It will keep trying.")).
				FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
		}
		apps := n2NotifApps(notif, r.MutedApps)
		if len(apps) == 0 {
			return
		}
		// rounded-md border; the header px-3 pt-2; divide-y rows px-3 py-2.
		ui.Column(c.Key("n2-notif-apps")).Radius(radiusMd).BorderWidth(1, 1, 1, 1).BorderColor(p.Border).Children(func() {
			d6Xs(c, p, T("settings.personal.notificationApps", "Apps (switch off to mute)")).Padding(sgFieldY, sgListItemPad, 0, sgListItemPad)
			for i, x := range apps {
				row := ui.Row(c.Key("n2-app-"+x.BundleID)).AlignItems(ui.Center).Gap(sgRowGapX).Padding(sgFieldY, sgListItemPad)
				if i > 0 {
					row.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
				}
				on := !slices.Contains(r.MutedApps, x.BundleID)
				row.Children(func() {
					// The label: clicking the name toggles too.
					t := ui.ButtonBase(c.Key("label")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(sgInlineX).Label(x.App).Children(func() {
						d6Sm(c, p, x.App).MaxLines(1).Ellipsis("…").Grow(1).Basis(0).MinWidth(0)
						if x.Count > 0 {
							d6Xs(c, p, strconv.Itoa(x.Count)).FontFeatures("tnum").Shrink(0)
						}
					})
					toggled := t.Clicked()
					if sSwitch(c.Key("switch"), p, x.App, on) {
						toggled = true
					}
					if toggled {
						a.n2ToggleMuted(st, r, x.BundleID, on)
					}
				})
			}
		})
	})
}
