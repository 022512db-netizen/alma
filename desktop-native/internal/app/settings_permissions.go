package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// PermissionsSettings.tsx: one Card with the heading and the
// PermissionsChecklist (PermissionCard rows) over usePermissions, which
// main keeps live by polling TCC every 1.5s (watchPlatformPermissions).

func init() { settingsPages["permissions"] = (*App).settingsPermissions }

// permItem and permPlatform are PermissionItem and PlatformPermissions;
// every item Alma knows is actionable while not granted.
type permItem struct {
	key      string
	granted  bool
	required bool
}

type permPlatform struct {
	platform  string
	supported bool
	items     []permItem
}

// permProbe reads the OS state and permRequest runs the request flow;
// the e2e test swaps them for fixed states.
var (
	permProbe   = permProbeOS
	permRequest = permRequestOS
)

// permPrivacyPaneURL is the deeplink to the privacy page anchor
// (Privacy_Accessibility, ...): the PrivacySecurity.extension pane of
// System Settings is macOS 13+; macOS 12's System Preferences has the
// older security pane.
func permPrivacyPaneURL(anchor string) string {
	if v := n1MacMajorVersion(); v > 0 && v < 13 {
		return "x-apple.systempreferences:com.apple.preference.security?" + anchor
	}
	return "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?" + anchor
}

// permPollEvery is watchPlatformPermissions' interval.
const permPollEvery = 1500 * time.Millisecond

type permState struct {
	data   *permPlatform
	probed time.Time
}

// permMount is what the mounted checklist keeps, dropped when the tab is
// left as React's ref is. The toast is for the moment the last required
// permission is granted: a checklist that has seen one missing (sawMissing)
// and then sees them all. Opening the page with everything already granted
// shows the green checks and no toast (Discord: Lifesign).
type permMount struct{ toastFired, sawMissing bool }

func (a *App) settingsPermissions(c *ui.Context, p *theme.Palette) {
	st := pageState[permState](&a.sw, "permissions")
	T := i18n.T
	now := c.Now()
	if st.data == nil || now.Sub(st.probed) >= permPollEvery {
		d := permProbe()
		st.data, st.probed = &d, now
	}
	c.After(permPollEvery - now.Sub(st.probed))

	root := ui.Column(c.Key("permissions-page"))
	mount := ui.Local(root, permMount{}, func() permMount { return permMount{} })
	root.Children(func() {
		sCard(c.Key("permissions"), p, func() {
			ui.Column(c).Gap(sgTextY).Children(func() {
				ui.Text(c, T("settings.permissions.heading", "System permissions")).FontSize(swTitleSize).FontWeight(500).
					LineHeight(swTitleLH / swTitleSize).TextColor(p.Foreground)
				for _, k := range []string{"intro", "local"} {
					ui.Text(c, T("settings.permissions."+k, "")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
				}
			})
			a.permChecklist(c, p, st, mount)
		})
	})
}

// permChecklist is PermissionsChecklist.
func (a *App) permChecklist(c *ui.Context, p *theme.Palette, st *permState, mount *permMount) {
	T := i18n.T
	muted := func(s string) {
		ui.Text(c, s).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground).Padding(sgStackY, 0)
	}
	d := st.data
	if d == nil {
		muted(T("settings.permissions.checking", "Checking permissions…"))
		return
	}
	if len(d.items) == 0 {
		muted(T("settings.permissions.noneRequired", "No permissions are needed on {{platform}}.", "platform", permDisplayPlatform(d.platform)))
		return
	}
	all := true
	for _, it := range d.items {
		all = all && (!it.required || it.granted)
	}
	if !all {
		mount.sawMissing = true
	}
	if all && mount.sawMissing && !mount.toastFired {
		mount.toastFired = true
		// toast(title, {description, duration: 6000}). The Settings window
		// has no Toaster natively; the main window's shows it.
		a.pushToast(toastPlain, T("settings.permissions.toastTitle", "Permissions granted"),
			T("settings.permissions.toastDesc", "Alma can now read your focused window and capture screen context."))
	}
	divider := p.Border.Alpha(0.6)
	ui.Column(c).Children(func() {
		for i, it := range d.items {
			row := ui.Row(c.Key(it.key)).AlignItems(ui.Start).Gap(sgEControlX).Padding(sgStackY, 0)
			if i > 0 {
				row.BorderWidth(sgRule, 0, 0, 0).BorderColor(divider)
			}
			row.Children(func() { a.permRow(c, p, st, it) })
		}
		if all {
			ui.Row(c).AlignItems(ui.Center).Gap(sgIconX).Padding(sgStackY, 0, 0, 0).BorderWidth(sgRule, 0, 0, 0).BorderColor(divider).Children(func() {
				ui.Icon(c, siCheck).Size(13, 13).TextColor(p.MutedForeground)
				ui.Text(c, T("settings.permissions.allSet", "All set.")).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			})
		}
	})
}

// permRow is PermissionCard: the glyph box, the name over its reason,
// and Grant while the permission is missing.
func (a *App) permRow(c *ui.Context, p *theme.Palette, st *permState, it permItem) {
	T := i18n.T
	icon := siPermShield
	switch it.key {
	case "accessibility":
		icon = siPermAccessibility
	case "screen_recording":
		icon = siPermMonitorUp
	}
	fg := p.MutedForeground
	if it.granted {
		// Granted reads at a glance: a green check (emerald, as a PR's
		// "Can be merged").
		icon, fg = siPermCheck, artGEmerald600
		if p.Dark {
			fg = artGEmerald400
		}
	}
	box := ui.Box(c).Size(22.75, 22.75).Margin(sgENudgeY, 0, 0, 0).Shrink(0).Radius(swCardRadius).Background(p.Muted).
		Justify(ui.Center).AlignItems(ui.Center)
	fg = fadeColor(box, fgKey{}, fg, hoverDuration) // transition-colors
	box.Children(func() { ui.Icon(c, icon).Size(13, 13).TextColor(fg) })
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(sgTextY).Children(func() {
		ui.Text(c, T("settings.permissions.items."+it.key+".label", it.key)).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground)
		ui.Text(c, T("settings.permissions.items."+it.key+".description", "")).FontSize(textXs).LineHeight(1.625).TextColor(p.MutedForeground)
	})
	if !it.granted {
		if sButton(c.Key("grant"), p, btnOutlineSm, T("settings.permissions.grant", "Grant"), false).Shrink(0).Clicked() {
			key := it.key
			go func() {
				permRequest(key)
				d := permProbe()
				a.update(func() { st.data, st.probed = &d, time.Time{} })
			}()
		}
	}
}

// permDisplayPlatform is displayPlatform.
func permDisplayPlatform(p string) string {
	switch p {
	case "darwin":
		return "macOS"
	case "win32":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return p
}
