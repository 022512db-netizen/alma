package app

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings → Remote Access, origin/main's additions:
//   - 62685f9c DeviceNameField: the name phones list this computer under,
//     saved on its own (not through the window's Save) so the relay
//     re-registers at once; the placeholder is the automatic name.
//   - a1b65834 PairedPhones: one row per phone (keyed by its id), each
//     with a Remove button and a confirmation AlertDialog.
//   - e5602717 the Linux firewall hint under the paired phones.

// n1MaxDeviceNameLength matches MAX_DEVICE_NAME_LENGTH in
// electron/mobile-identity.ts.
const n1MaxDeviceNameLength = 60

type n1MRState struct {
	nameInit   bool
	nameStored string // the stored value the field last followed
	name       string
	nameSaving bool
	nameSaved  int // generation of the "Saved" flash; 0 = none
	nameGen    int
	nameErr    string

	// y1: 2846501e the Windows Firewall hint's Allow button.
	fwBusy bool
	fwErr  string

	remove     g4Dlg
	removeID   string
	removeName string
	removeRev  bool
	removeBusy bool
	removeErr  string
}

// n1DeviceNameField is DeviceNameField (space-y-2): label, the Input with
// an outline sm Save, the hint and an error.
func (a *App) n1DeviceNameField(c *ui.Context, p *theme.Palette, autoName string) {
	T := i18n.T
	st := &a.n1.mr
	stored, _ := a.sw.saved["deviceName"].(string)
	if !st.nameInit || stored != st.nameStored {
		st.nameInit, st.nameStored, st.name = true, stored, stored // useEffect(setValue(stored))
	}
	if utf8.RuneCountInString(st.name) > n1MaxDeviceNameLength {
		st.name = string([]rune(st.name)[:n1MaxDeviceNameLength])
	}
	dirty := strings.TrimSpace(st.name) != strings.TrimSpace(stored)
	prev := st.name
	ui.Column(c).Gap(6.5).Children(func() {
		ui.Text(c, T("settings.mobileRelay.deviceName", "Device name")).FontSize(textSm).FontWeight(500).LineHeight(lhSm).
			TextColor(p.Foreground).TextAlign(ui.Start).Margin(0, 0, 3.25, 0) // p3: index.css caption margin 0.75rem over the space-y-2
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Children(func() {
			in := g5Input(c.Key("n1-mr-devname"), p, &st.name, autoName).Grow(1).OnTextKey(e2ImeEnter) // e2_ime.go: !isComposing
			if in.Submitted() {
				a.n1SaveDeviceName()
			}
			var icon *ui.SVG
			spin := false
			label := T("settings.mobileRelay.deviceNameSave", "Save")
			switch {
			case st.nameSaving:
				icon, spin = siMobileRelayLoaderCircle, true
			case st.nameSaved != 0:
				icon, label = siMobileRelayCheck, T("settings.mobileRelay.deviceNameSaved", "Saved")
			}
			if g5Button(c.Key("n1-mr-devname-save"), p, g5Btn{v: g5Outline, sm: true, icon: icon, iconGap: 4.875, spin: spin,
				disabled: !dirty || st.nameSaving}, label).Clicked() {
				a.n1SaveDeviceName()
			}
		})
		ui.Text(c, T("settings.mobileRelay.deviceNameHint", "How your phone and other devices list this computer. Leave empty to use the name from the system.")).
			FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start)
		if st.nameErr != "" {
			ui.Text(c, st.nameErr).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive).TextAlign(ui.Start)
		}
	})
	if st.name != prev {
		st.nameSaved = 0 // onChange: setSaved(false)
	}
}

// n1SaveDeviceName is DeviceNameField's save: updateSettings({deviceName})
// at once, a 2s "Saved".
func (a *App) n1SaveDeviceName() {
	st := &a.n1.mr
	stored, _ := a.sw.saved["deviceName"].(string)
	v := strings.TrimSpace(st.name)
	if v == strings.TrimSpace(stored) || st.nameSaving || a.client == nil {
		return
	}
	st.nameSaving, st.nameErr = true, ""
	client, s := a.client, &a.sw
	go func() {
		err := client.UpdateSettings(a.ctx, map[string]any{"deviceName": v})
		a.update(func() {
			st.nameSaving = false
			if err != nil {
				st.nameErr = err.Error()
				return
			}
			for _, m := range []map[string]any{s.saved, s.local, a.settingsTree} {
				if m != nil {
					m["deviceName"] = v
				}
			}
			st.nameGen++
			gen := st.nameGen
			st.nameSaved = gen
			time.AfterFunc(2*time.Second, func() {
				a.update(func() {
					if st.nameSaved == gen {
						st.nameSaved = 0
					}
				})
			})
		})
	}()
}

// n1LanFirewallHint is the lanFirewall note: rounded-md border bg-muted/50
// px-3 py-2 text-xs muted, space-y-1.5, the allow command in a
// select-all mono block.
func n1LanFirewallHint(c *ui.Context, p *theme.Palette, fw *api.N1MobileRelayLanFirewall) {
	if fw == nil {
		return
	}
	port := strconv.Itoa(fw.Port)
	cmd := "sudo firewall-cmd --permanent --add-port=" + port + "/tcp && sudo firewall-cmd --reload"
	if fw.Name == "ufw" {
		cmd = "sudo ufw allow " + port + "/tcp"
	}
	ui.Column(c).Gap(4.875).Padding(6.5, 9.75).Radius(swCardRadius).Border(1, p.Border).Background(p.Muted.Alpha(0.5)).Children(func() {
		ui.Text(c, i18n.T("settings.mobileRelay.firewallHint",
			"{{name}} is on, so a phone on the same Wi-Fi goes through the relay. Allow TCP {{port}} to connect directly:",
			"name", fw.Name, "port", fw.Port)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).TextAlign(ui.Start)
		ui.Text(c, cmd).Font(theme.FontMono).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).TextAlign(ui.Start).Selectable()
	})
}

// n1PairedPhones is PairedPhones with a1b65834: rows keyed by the phone's
// id, an icon-xs ghost Trash2 on each (hover text-destructive) that opens
// the remove AlertDialog. refresh reloads the status afterwards.
func (a *App) n1PairedPhones(c *ui.Context, p *theme.Palette, phones *api.MobileRelayPhones, refresh func()) {
	T := i18n.T
	if phones == nil || (!phones.ConnectedNow && phones.LastSeenAt == nil && len(phones.Devices) == 0) {
		mobileRelayPhonesList(c, p, phones) // the dashed "No phone" row
		return
	}
	st := &a.n1.mr
	justNow := T("settings.mobileRelay.phones.justNow", "just now")
	unnamed := T("settings.mobileRelay.phones.unnamed", "Your phone")
	type row struct {
		id, name, detail string
		revocable        bool
		connected        bool
		lastSeenAt       *int64
	}
	var rows []row
	if len(phones.Devices) > 0 {
		best := 0
		for i, d := range phones.Devices {
			if i > 0 && mobileRelayI64(d.LastSeenAt) > mobileRelayI64(phones.Devices[best].LastSeenAt) {
				best = i
			}
		}
		for i, d := range phones.Devices {
			r := row{id: d.ID, revocable: d.Revocable, name: mobileRelayStr(d.Name), connected: phones.ConnectedNow && i == best, lastSeenAt: d.LastSeenAt}
			if r.name == "" {
				r.name = unnamed
			}
			if v := mobileRelayStr(d.AppVersion); v != "" {
				r.detail = "Alma " + v
			}
			if r.lastSeenAt == nil {
				r.lastSeenAt = phones.LastSeenAt
			}
			rows = append(rows, r)
		}
	} else {
		rows = []row{{name: unnamed, connected: phones.ConnectedNow, lastSeenAt: phones.LastSeenAt}}
	}
	ui.Column(c).Radius(swCardRadius).Border(1, p.Border).Children(func() {
		for i, r := range rows {
			key := r.id
			if key == "" {
				key = "phone-" + strconv.Itoa(i)
			}
			el := ui.Row(c.Key(key)).Gap(9.75).AlignItems(ui.Center).Padding(8.125, 9.75)
			if i > 0 {
				el.Border(1, p.Border).BorderWidth(1, 0, 0, 0)
			}
			el.Children(func() {
				ui.Icon(c, siMobileRelaySmartphone).Size(16, 16).TextColor(p.MutedForeground).Shrink(0)
				ui.Row(c).Grow(1).MinWidth(0).Gap(6.5).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, r.name).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).
						MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
					if r.detail != "" {
						ui.Text(c, r.detail).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Shrink(0)
					}
				})
				ui.Row(c).Gap(6.5).AlignItems(ui.Center).Shrink(0).Children(func() {
					if r.connected {
						g5Dot(c, g5Green500)
						ui.Text(c, T("settings.mobileRelay.phones.connectedNow", "Connected now")).FontSize(textXs).FontWeight(500).
							LineHeight(lhXs).TextColor(p.Foreground)
					} else if r.lastSeenAt != nil {
						ui.Text(c, T("settings.mobileRelay.phones.lastSeen", "Last seen {{when}}", "when", mobileRelayLastSeen(*r.lastSeenAt, justNow))).
							FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					}
				})
				if r.id != "" {
					if n1WsIconBtn(c.Key("rm"), p, siWsTrash2, T("settings.mobileRelay.phones.remove", "Remove phone"),
						p.MutedForeground, p.Destructive, n1WsIconXs, 1).Clicked() {
						st.removeErr = ""
						st.removeID, st.removeName, st.removeRev = r.id, r.name, r.revocable
						st.remove.open = true
					}
				}
			})
		}
	})

	a.g4Modal(c, p, "n1-mr-remove", &st.remove, true, func(panel ui.Element) {
		desc := T("settings.mobileRelay.phones.removeDescriptionLegacy",
			"This phone stops getting notifications from this computer. It runs an older Alma that cannot be signed out one by one: update Alma on it, or regenerate the connect code to cut off every paired phone.")
		if st.removeRev {
			desc = T("settings.mobileRelay.phones.removeDescription",
				"This phone loses access to this computer and stops getting notifications from it. To use it again, scan the pairing code on this page.")
		}
		g4AlertHeader(c, p, T("settings.mobileRelay.phones.removeTitle", "Remove “{{name}}”?", "name", st.removeName), func() {
			g4Sm(c, desc, p.MutedForeground)
		})
		if st.removeErr != "" {
			g4Xs(c, st.removeErr, p.Destructive).TextAlign(ui.Start)
		}
		g4AlertFooter(c, func() {
			if g4Btn(c.Key("n1-mr-rm-cancel"), p, g4B{v: g4Outline, label: T("common.cancel", "Cancel"), disabled: st.removeBusy}).Clicked() && !st.removeBusy {
				st.remove.open = false
			}
			o := g4B{v: g4Danger, label: T("settings.mobileRelay.phones.removeConfirm", "Remove"), disabled: st.removeBusy}
			if st.removeBusy {
				o.icon, o.spin, o.iconSize = siMobileRelayLoaderCircle, true, 14
			}
			if g4Btn(c.Key("n1-mr-rm-ok"), p, o).Clicked() && !st.removeBusy {
				a.n1RemovePhone(refresh)
			}
		})
	})
	if !st.remove.open && st.removeBusy {
		st.remove.open = true // onOpenChange ignores a close while busy
	}
}

func (a *App) n1RemovePhone(refresh func()) {
	st := &a.n1.mr
	if st.removeID == "" || a.client == nil {
		return
	}
	st.removeBusy, st.removeErr = true, ""
	client, id := a.client, st.removeID
	go func() {
		err := client.N1RemovePairedPhone(a.ctx, id)
		a.update(func() {
			st.removeBusy = false
			if err != nil {
				st.removeErr = err.Error()
				return
			}
			st.remove.open = false
			if refresh != nil {
				refresh()
			}
		})
	}()
}

// n1MRRefresh is mutateStatus: reload the relay status now.
func (a *App) n1MRRefresh(st *mobileRelayState) func() {
	return func() {
		client := a.client
		if client == nil {
			return
		}
		go func() {
			r, err := client.MobileRelayStatus(a.ctx)
			if err != nil {
				return
			}
			a.update(func() { st.status = r })
		}()
	}
}
