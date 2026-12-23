package app

// Browser environments (preview/EnvironmentDialog.tsx,
// EnvironmentsSection.tsx) and the KeyRound cookie-import popover
// (preview/CookieImportPopover.tsx).

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// bpEnvColors is ENVIRONMENT_COLORS.
var bpEnvColors = []string{"#3b82f6", "#22a55b", "#f08c2e", "#e5484d", "#8e5cd9", "#e2559c", "#14a3a3", "#d6a616"}

type bpEnvDialog struct {
	open  bool
	pres  presence
	edit  *bpEnv // nil = new
	name  string
	color string
	err   string
	focus bool
	then  func(id string) // runs with the new environment's id
}

// bpEnvs reads settings.browser.environments.
func (a *App) bpEnvs() []bpEnv {
	br, _ := a.settingsTree["browser"].(map[string]any)
	raw, ok := br["environments"].([]any)
	if !ok {
		return nil
	}
	out := make([]bpEnv, 0, len(raw))
	for _, r := range raw {
		m, _ := r.(map[string]any)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		col, _ := m["color"].(string)
		if id == "" || strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, bpEnv{ID: id, Name: name, Color: bpEnvHex(col)})
	}
	return out
}

// bpEnvNamed maps CSS colour names, which `alma iab env` and older
// clients store as given, onto the palette.
var bpEnvNamed = map[string]string{
	"blue": "#3b82f6", "green": "#22a55b", "orange": "#f08c2e", "red": "#e5484d",
	"purple": "#8e5cd9", "violet": "#8e5cd9", "pink": "#e2559c", "magenta": "#e2559c",
	"teal": "#14a3a3", "cyan": "#14a3a3", "yellow": "#d6a616", "gold": "#d6a616",
	"gray": "#8b8d98", "grey": "#8b8d98", "black": "#1f2023", "white": "#f4f4f5",
}

// bpEnvHex is an environment's colour as a hex ui.Hex takes: a palette
// colour for a CSS name, the first one for anything else. Painting
// ui.Hex("pink") panicked, and the whole app went down the moment a tab
// of that environment was drawn (Discord: Been, `--env TU`).
func bpEnvHex(col string) string {
	col = strings.TrimSpace(col)
	if h, ok := bpEnvNamed[strings.ToLower(col)]; ok {
		return h
	}
	if h := strings.TrimPrefix(col, "#"); len(col) == len(h)+1 && (len(h) == 3 || len(h) == 4 || len(h) == 6 || len(h) == 8) {
		if _, err := strconv.ParseUint(h, 16, 64); err == nil {
			return col
		}
	}
	return bpEnvColors[0]
}

// bpSaveEnvs writes the list to settings (and the local tree at once).
func (a *App) bpSaveEnvs(list []bpEnv) {
	arr := make([]any, len(list))
	for i, e := range list {
		arr[i] = map[string]any{"id": e.ID, "name": e.Name, "color": e.Color}
	}
	if a.settingsTree == nil {
		a.settingsTree = map[string]any{}
	}
	br, _ := a.settingsTree["browser"].(map[string]any)
	if br == nil {
		br = map[string]any{}
		a.settingsTree["browser"] = br
	}
	br["environments"] = arr
	if a.client == nil {
		return
	}
	go func() {
		if err := a.client.UpdateSettings(a.ctx, map[string]any{"browser": map[string]any{"environments": arr}}); err != nil {
			a.update(func() { a.showError(err.Error()) })
		}
	}()
}

func bpNewEnvID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// bpOpenEnvDialog opens the create (nil) or edit dialog.
func (a *App) bpOpenEnvDialog(e *bpEnv) {
	d := &a.bpS().envDlg
	d.open, d.edit, d.err, d.focus, d.then = true, e, "", true, nil
	if e != nil {
		d.name, d.color = e.Name, e.Color
		return
	}
	used := map[string]bool{}
	for _, x := range a.bpEnvs() {
		used[x.Color] = true
	}
	d.name, d.color = "", bpEnvColors[0]
	for _, col := range bpEnvColors {
		if !used[col] {
			d.color = col
			break
		}
	}
}

func (a *App) bpEnvSubmit() {
	d := &a.bpS().envDlg
	name := strings.TrimSpace(d.name)
	if name == "" {
		return
	}
	list := a.bpEnvs()
	if a.w2EnvNameTaken(name, d.edit) { // w2: "default" is reserved too; the dialog shows it live
		return
	}
	name = w2EnvNameCap(name)
	id := ""
	if d.edit == nil {
		id = bpNewEnvID()
		list = append(list, bpEnv{ID: id, Name: name, Color: d.color})
	} else {
		for i := range list {
			if list[i].ID == d.edit.ID {
				list[i].Name, list[i].Color = name, d.color
			}
		}
	}
	a.bpSaveEnvs(list)
	d.open = false
	if id != "" && d.then != nil { // only the menus' "New environment…" opens a tab
		d.then(id)
	}
}

func (a *App) bpEnvDelete(e bpEnv) {
	var keep []bpEnv
	for _, x := range a.bpEnvs() {
		if x.ID != e.ID {
			keep = append(keep, x)
		}
	}
	a.bpSaveEnvs(keep)
	a.bpCloseEnvTabs(e.ID)
}

// bpEnvDot is EnvDot: a size-2 dot in the environment's color.
func bpEnvDot(c *ui.Context, col ui.Color, size float32) {
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Background(col)
}

// bpEnvDialogs draws the create/edit dialog and the delete confirm.
func (a *App) bpEnvDialogs(c *ui.Context, p *theme.Palette) {
	b := a.bpS()
	d := &b.envDlg
	title := i18n.T("artifactsUi.envNewTitle", "New environment")
	submit := i18n.T("artifactsUi.envCreate", "Create")
	if d.edit != nil {
		title, submit = i18n.T("artifactsUi.envEditTitle", "Edit environment"), i18n.T("common.save", "Save")
	}
	cvDialog(c, p, "bp-env-dlg", &d.pres, d.open, func() { d.open = false }, func() {
		ui.Column(c).FillWidth().Padding(19.5).Gap(13).Children(func() {
			ui.Column(c).Gap(4.875).Children(func() {
				ui.Text(c, title).FontSize(textBody).FontWeight(600).TextColor(p.Foreground)
				ui.Text(c, i18n.T("artifactsUi.envDialogDesc", "Tabs in this environment keep their own cookies and storage, separate from every other environment.")).
					FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			})
			ui.Column(c).Gap(6.5).Children(func() {
				d.name = w2EnvNameCap(d.name) // maxLength={40}
				in := ui.TextInputBase(c.Key("bp-env-name"), &d.name).FillWidth().Height(29.25).Padding(0, 9.75).
					FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Radius(radiusMd).Border(1, p.Input).
					Placeholder(i18n.T("artifactsUi.envNamePlaceholder", "e.g. Work, Personal, Test account")).PlaceholderColor(p.MutedForeground)
				if d.focus {
					d.focus = false
					in.Focus()
				}
				if in.Focused() {
					in.Border(1, p.Ring)
				}
				if in.Submitted() {
					a.bpEnvSubmit()
				}
				if d.err == "" && a.w2EnvNameTaken(d.name, d.edit) { // the live `taken` hint
					ui.Text(c, i18n.T("artifactsUi.envNameTaken", "An environment with this name already exists.")).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
				if d.err != "" {
					ui.Text(c, d.err).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
			})
			ui.Column(c).Gap(6.5).Children(func() {
				ui.Text(c, i18n.T("artifactsUi.envColor", "Color")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
				ui.Row(c).Gap(6.5).Wrap().Children(func() {
					for _, col := range bpEnvColors {
						col := col
						sw := ui.ButtonBase(c.Key("bp-sw-"+col)).Size(22.75, 22.75).Radius(11.375).Justify(ui.Center).AlignItems(ui.Center).
							Background(ui.Hex(col)).Label(col)
						if d.color == col {
							sw.Border(2, p.Foreground.Alpha(0.8))
						}
						if sw.Clicked() {
							d.color = col
						}
						sw.Children(func() {
							if d.color == col {
								ui.Icon(c, bpICheck).Size(11.375, 11.375).TextColor(ui.Hex("#ffffff"))
							}
						})
					}
				})
			})
			ui.Row(c).FillWidth().Justify(ui.End).Gap(6.5).Children(func() {
				if a.bpOutlineText(c.Key("bp-env-cancel"), p, i18n.T("common.cancel", "Cancel")).Clicked() {
					d.open = false
				}
				off := strings.TrimSpace(d.name) == "" || a.w2EnvNameTaken(d.name, d.edit)
				if mgBtn(c.Key("bp-env-ok"), p, btnOpt{V: btnPrimary, Label: submit, Disabled: off}).Clicked() && !off {
					a.bpEnvSubmit()
				}
			})
		})
	})

	open := b.envDel != nil
	var e bpEnv
	if open {
		e = *b.envDel
	}
	cvDialog(c, p, "bp-env-del", &b.envDelP, open, func() { b.envDel = nil }, func() {
		ui.Column(c).FillWidth().Padding(19.5).Gap(13).Children(func() {
			ui.Text(c, strings.ReplaceAll(i18n.T("artifactsUi.envDeleteTitle", "Delete “{{name}}”?"), "{{name}}", e.Name)).
				FontSize(textBody).FontWeight(600).TextColor(p.Foreground)
			ui.Text(c, i18n.T("artifactsUi.envDeleteDesc", "Its tabs will close, and everything it stored (sign-ins, cookies, site data) will be erased. This cannot be undone.")).
				FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(6.5).Children(func() {
				if a.bpOutlineText(c.Key("bp-del-cancel"), p, i18n.T("common.cancel", "Cancel")).Clicked() {
					b.envDel = nil
				}
				if mgBtn(c.Key("bp-del-ok"), p, btnOpt{V: btnDestructive, Label: i18n.T("common.delete", "Delete")}).Clicked() && open {
					a.bpEnvDelete(e)
					b.envDel = nil
				}
			})
		})
	})
}

// bpOutlineText is mgBtn outline (Cancel).
func (a *App) bpOutlineText(c *ui.Context, p *theme.Palette, label string) ui.Element {
	return mgBtn(c, p, btnOpt{V: btnOutline, Label: label})
}

// ---- KeyRound popover ----

func (a *App) bpCookieButton(c *ui.Context, p *theme.Palette, w *bpWs, t *bpTab) {
	b := a.bpS()
	label := i18n.T("artifactsUi.reuseBrowserLoginTitle", "Reuse a browser login (import cookies from Safari, Chrome, Edge, Brave…)")
	if runtime.GOOS == "linux" {
		label = i18n.T("artifactsUi.reuseBrowserLoginTitleLinux", "Reuse a browser login (import cookies from Chrome, Edge, Brave…)")
	}
	cookies := runtime.GOOS == "darwin" || runtime.GOOS == "linux" // not on Windows yet (bp_cookies_other.go)
	if !cookies {
		label = i18n.T("artifactsUi.envSectionTitle", "Environments")
	}
	btn := ui.ButtonBase(c.Key("bp-cookies")).Size(19.5, 19.5).Shrink(0).Radius(radiusMd).Justify(ui.Center).AlignItems(ui.Center).
		Label(label).Tooltip(label)
	if b.cookieOpen {
		btn.Background(p.Muted)
	} else if btn.Hovered() {
		btn.Background(p.Muted)
	}
	btn.Transition(colorFade(hoverDuration))
	btn.Children(func() { ui.Icon(c, bpIKeyRound).Size(11.375, 11.375).TextColor(p.Foreground) })
	if btn.Clicked() {
		b.cookieOpen = !b.cookieOpen
		if b.cookieOpen && cookies {
			a.bpLoadProfiles()
		}
	}
	open := b.cookieOpen
	shown := b.cookiePres.shown(open)
	if !shown {
		return
	}
	ui.PopoverBase(c, btn, &shown, func(panel ui.Element) {
		panel.AttachTo(btn, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0)
		b.cookiePres.radix(panel, open, 0, -slide, 0, 0)
		popShadow(panel.Width(234).Radius(radiusMd).Background(p.Popover).Border(1, p.Border).Clip(), p)
		panel.Children(func() {
			a.bpEnvSection(c, p, w, t)
			if !cookies {
				return
			}
			ui.Column(c).FillWidth().Padding(8.125, 9.75).Gap(1.625).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				ui.Text(c, i18n.T("artifactsUi.reuseBrowserLogin", "Reuse a browser login")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground)
				desc := i18n.T("artifactsUi.reuseBrowserLoginDesc", "Import cookies from a browser profile so this preview is already signed in. macOS may ask for Keychain or Full Disk Access.")
				if runtime.GOOS == "linux" {
					desc = i18n.T("artifactsUi.reuseBrowserLoginDescLinux", "Import cookies from a browser profile so this preview is already signed in. Your keyring may ask to unlock the first time.")
				}
				ui.Text(c, desc).
					FontSize(8.9375).LineHeight(1.4).TextColor(p.MutedForeground)
				if e, ok := a.bpEnvByID(t.envID); ok {
					ui.Row(c).Gap(4.875).AlignItems(ui.Center).Margin(3.25, 0, 0, 0).Children(func() {
						bpEnvDot(c, ui.Hex(e.Color), 6.5)
						ui.Text(c, strings.ReplaceAll(i18n.T("artifactsUi.envImportInto", "Imports into {{name}}"), "{{name}}", e.Name)).
							FontSize(8.9375).TextColor(p.MutedForeground)
					})
				}
			})
			ui.Scroll(c.Key("bp-prof")).FillWidth().MaxHeight(208).Padding(3.25, 0).Children(func() {
				switch {
				case b.profLoading:
					ui.Row(c).Padding(9.75).Gap(6.5).AlignItems(ui.Center).Children(func() {
						ic := ui.Icon(c.Key("sp"), bpILoader2).Size(11.375, 11.375).TextColor(p.MutedForeground)
						ic.TransformOrigin(0.5, 0.5).Spinning("spin", time.Second)
						ui.Text(c, i18n.T("artifactsUi.findingProfiles", "Finding browser profiles…")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
					})
				case len(b.profiles) == 0 && len(b.profMissing) == 0:
					ui.Text(c, i18n.T("artifactsUi.noProfilesFound", "No supported browser profiles found.")).
						FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).Padding(9.75)
				}
				for _, pr := range b.profiles {
					pr := pr
					row := ui.ButtonBase(c.Key("bp-pr-"+pr.ID)).FillWidth().Padding(6.5, 9.75).Gap(8.125).AlignItems(ui.Center).
						Label(pr.AppName).Disabled(b.importing != "")
					if row.Hovered() {
						row.Background(p.Muted)
					}
					if row.Clicked() && b.importing == "" && open {
						a.bpImportProfile(w, t, pr)
					}
					row.Children(func() {
						ui.Row(c).Size(22.75, 22.75).Shrink(0).Radius(11.375).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, bpIUserRound).Size(11.375, 11.375).TextColor(p.MutedForeground)
						})
						ui.Column(c).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).MinWidth(0).Children(func() {
								ui.Text(c, pr.AppName).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground).NoWrap()
								if pr.ProfileName != "" && pr.ProfileName != pr.ProfileDirectoryName {
									ui.Text(c, " · "+pr.ProfileName).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).SingleLine().Shrink(1).MinWidth(0)
								}
							})
							sub := pr.UserName
							if sub == "" {
								sub = pr.GaiaName
							}
							if sub == "" {
								sub = pr.ProfileDirectoryName
							}
							ui.Text(c, sub).FontSize(8.9375).TextColor(p.MutedForeground).SingleLine()
						})
						if b.importing == pr.ID {
							ic := ui.Icon(c.Key("sp"), bpILoader2).Size(11.375, 11.375).Shrink(0).TextColor(p.MutedForeground)
							ic.TransformOrigin(0.5, 0.5).Spinning("spin", time.Second)
						}
					})
				}
				for _, m := range b.profMissing {
					bpMissingRow(c, p, m)
				}
			})
		})
		if open && (panel.PressedOutside() || panel.OverlayShortcut(0, ui.KeyEscape)) && !b.envDlg.open && b.envDel == nil && b.dataClr == nil {
			b.cookieOpen = false
		}
	})
}

func (a *App) bpEnvByID(id string) (bpEnv, bool) {
	for _, e := range a.bpEnvs() {
		if e.ID == id && id != "" {
			return e, true
		}
	}
	return bpEnv{}, false
}

// bpEnvPick is an environment's name in the key button's menu: ticked on
// the tab's own, and a click moves the tab there as the tab menu's
// "Switch environment" does (a page opens again beside itself). The names
// were plain text, and clicking one did nothing (Discord: qiuyu).
func (a *App) bpEnvPick(c *ui.Context, p *theme.Palette, w *bpWs, t *bpTab, id, name string, dot ui.Color) {
	cur := t.envID == id
	bt := ui.ButtonBase(c.Key("pick")).Height(22.75).Grow(1).MinWidth(0).Gap(6.5).Padding(0, 3.25).Radius(radiusSm).
		AlignItems(ui.Center).Label(name).Selected(cur)
	if bt.Hovered() {
		bt.Background(p.Muted)
	} else {
		bt.Background(ui.Color{}) // Selected paints the accent, dark under the name
	}
	if bt.Clicked() {
		a.bpS().cookieOpen = false
		if !cur {
			a.bpOpenInEnv(w, t, id)
		}
	}
	bt.Children(func() {
		bpEnvDot(c, dot, 6.5)
		ui.Text(c, name).FontSize(textXs).LineHeight(lhXs).TextColor(p.Foreground).SingleLine().Grow(1).MinWidth(0)
		if cur {
			ui.Icon(c, bpICheck).Size(11.375, 11.375).Shrink(0).TextColor(p.MutedForeground)
		}
	})
}

// bpEnvSection is EnvironmentsSection: the environments with edit and
// delete, and "New environment".
func (a *App) bpEnvSection(c *ui.Context, p *theme.Palette, w *bpWs, t *bpTab) {
	b := a.bpS()
	ui.Column(c.Key("bp-envs")).FillWidth().Padding(8.125, 9.75).Gap(3.25).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Text(c, i18n.T("artifactsUi.envSectionTitle", "Environments")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground)
		ui.Text(c, i18n.T("artifactsUi.envSectionDesc", "Each environment keeps its own sign-ins, so one site can be open with different accounts.")).
			FontSize(8.9375).LineHeight(1.4).TextColor(p.MutedForeground)
		envs := a.bpEnvs()
		if len(envs) > 0 { // the way back, once there is somewhere to go
			ui.Row(c.Key("bp-env-default")).FillWidth().Height(22.75).AlignItems(ui.Center).Children(func() {
				a.bpEnvPick(c, p, w, t, "", i18n.T("artifactsUi.envDefault", "Default"), p.MutedForeground.Alpha(0.4))
			})
		}
		for _, e := range envs {
			e := e
			ui.Row(c.Key("bp-env-" + e.ID)).FillWidth().Height(22.75).Gap(3.25).AlignItems(ui.Center).Children(func() {
				a.bpEnvPick(c, p, w, t, e.ID, e.Name, ui.Hex(e.Color))
				if a.bpBtn(c, p, "edit", bpIPencil, i18n.T("artifactsUi.envEdit", "Edit"), true, false) {
					cp := e
					a.bpOpenEnvDialog(&cp)
				}
				if a.bpBtn(c, p, "del", bpITrash2, i18n.T("artifactsUi.envDelete", "Delete environment"), true, false) {
					cp := e
					b.envDel = &cp
				}
			})
		}
		nb := ui.ButtonBase(c.Key("bp-env-new")).FillWidth().Height(22.75).Gap(6.5).Padding(0, 3.25).Radius(radiusSm).AlignItems(ui.Center).
			Label(i18n.T("artifactsUi.envNew", "New environment"))
		if nb.Hovered() {
			nb.Background(p.Muted)
		}
		if nb.Clicked() {
			a.bpOpenEnvDialog(nil)
		}
		nb.Children(func() {
			ui.Icon(c, bpIPlus).Size(11.375, 11.375).TextColor(p.MutedForeground)
			ui.Text(c, i18n.T("artifactsUi.envNew", "New environment")).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
		})
		a.bpClearDataRow(c, p, t)
	})
}

// bpLoadProfiles scans this Mac's browser profiles each time the popover
// opens, so a browser installed or first run since shows up. The scan is
// local, not GET /api/iab/profiles: the cookies are read on this machine,
// and a remote server would list its own Mac's browsers.
func (a *App) bpLoadProfiles() {
	b := a.bpS()
	if b.profScanning {
		return
	}
	b.profScanning = true
	b.profLoading = !b.profLoaded
	home, _ := os.UserHomeDir()
	go func() {
		list, missing := bpScanProfiles(home, func(app string) bool { return bpInstalled(home, app) })
		a.update(func() {
			b.profScanning, b.profLoading, b.profLoaded = false, false, true
			b.profiles, b.profMissing = list, missing
		})
	}()
}

// bpImportProfile copies a browser profile's cookies (Safari or Chromium)
// into the tab's environment session, then reloads the page.
func (a *App) bpImportProfile(w *bpWs, t *bpTab, pr api.BpProfile) {
	b := a.bpS()
	b.importing = pr.ID
	sess := a.bpSessionOn(w.host, t.envID)
	go func() {
		cookies, err := bpReadProfileCookies(pr)
		n := 0
		if err == nil {
			for _, ck := range cookies {
				if sess.Cookies.Set(ck) == nil {
					n++
				}
			}
		}
		a.update(func() {
			b.importing = ""
			if err != nil {
				a.showError(i18n.T("artifactsUi.importProfileFailed", "Could not import browser profile") + ": " + err.Error())
				return
			}
			title := i18n.T("artifactsUi.importedCookies", "Imported {{n}} cookies from {{app}}")
			title = strings.ReplaceAll(strings.ReplaceAll(title, "{{n}}", strconv.Itoa(n)), "{{app}}", pr.AppName)
			a.showSuccess(title, i18n.T("artifactsUi.importedCookiesDesc", "Reloading the preview so your logins take effect."))
			b.cookieOpen = false
			if t.view != nil {
				v := t.view
				go v.Page().Reload()
			}
		})
	}()
}

// bpOpenDiskAccess opens Full Disk Access in System Settings; the e2e
// test swaps it to see the click land without leaving the app.
var bpOpenDiskAccess = func() { openExternal(permPrivacyPaneURL("Privacy_AllFiles")) }

// bpMissingRow is a browser on this Mac with nothing to import, dimmed,
// saying why, where its profiles would be. One macOS won't let Alma read
// (macOS 27 keeps Chrome's data from other apps, without asking) is a
// button to Full Disk Access instead, the one way past it.
func bpMissingRow(c *ui.Context, p *theme.Palette, m bpMissing) {
	var why string
	mac := runtime.GOOS == "darwin"
	switch {
	case m.Why == bpNeverOpened && mac:
		why = i18n.T("artifactsUi.profileNeverOpened", "Not opened on this Mac yet")
	case m.Why == bpNeverOpened:
		why = i18n.T("artifactsUi.profileNeverOpenedHere", "Not opened yet")
	case m.Why == bpUnreadable && mac:
		why = i18n.T("artifactsUi.profileUnreadable", "Allow Full Disk Access to import")
	case m.Why == bpUnreadable:
		why = i18n.T("artifactsUi.profileUnreadableHere", "Can't read its profile folder")
	default:
		why = i18n.T("artifactsUi.profileNoCookies", "No sign-ins to import yet")
	}
	body := func(link bool) {
		ui.Row(c).Size(22.75, 22.75).Shrink(0).Radius(11.375).Background(p.Muted).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, bpIUserRound).Size(11.375, 11.375).TextColor(p.MutedForeground)
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, m.AppName).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.Foreground).SingleLine()
			ui.Text(c, why).FontSize(8.9375).TextColor(p.MutedForeground).SingleLine()
		})
		if link {
			ui.Icon(c, bpIExternalLink).Size(11.375, 11.375).Shrink(0).TextColor(p.MutedForeground)
		}
	}
	if m.Why != bpUnreadable || !mac {
		ui.Row(c.Key("bp-pr-missing-"+m.AppName)).FillWidth().Padding(6.5, 9.75).Gap(8.125).AlignItems(ui.Center).Opacity(0.6).Children(func() { body(false) })
		return
	}
	row := ui.ButtonBase(c.Key("bp-pr-missing-"+m.AppName)).FillWidth().Padding(6.5, 9.75).Gap(8.125).AlignItems(ui.Center).
		Label(m.AppName + " — " + why)
	if row.Hovered() {
		row.Background(p.Muted)
	}
	if row.Clicked() {
		bpOpenDiskAccess()
	}
	row.Children(func() { body(true) })
}
