package app

// Clear browsing data of the built-in browser (Discord: humorce): the
// KeyRound popover's last row clears what the current tab's environment
// stored (sign-ins, cookies, cache, site data) after a confirm, and its
// open tabs reload. Deleting an environment already erased its data
// (w2ForgetEnv); the Default environment, persist:alma-browser, had no way
// to be cleared short of deleting Alma's data folder.

import (
	"strings"

	mygo "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// bpClearEnv is the environment of envID, the Default one for "" or one
// since deleted.
func (a *App) bpClearEnv(envID string) bpEnv {
	if e, ok := a.bpEnvByID(envID); ok {
		return e
	}
	return bpEnv{Name: i18n.T("artifactsUi.envDefault", "Default")}
}

// bpClearDataRow is the popover's "Clear browsing data…" row, for t's
// environment.
func (a *App) bpClearDataRow(c *ui.Context, p *theme.Palette, t *bpTab) {
	b := a.bpS()
	label := i18n.T("artifactsUi.clearBrowsingData", "Clear browsing data…")
	row := ui.ButtonBase(c.Key("bp-clear-data")).FillWidth().Height(22.75).Gap(6.5).Padding(0, 3.25).Radius(radiusSm).AlignItems(ui.Center).
		Label(label).Disabled(b.dataClearing)
	if row.Hovered() {
		row.Background(p.Muted)
	}
	if row.Clicked() && !b.dataClearing {
		envID := ""
		if t != nil {
			envID = t.envID
		}
		e := a.bpClearEnv(envID)
		b.dataClr = &e
	}
	row.Children(func() {
		ui.Icon(c, bpITrash2).Size(11.375, 11.375).TextColor(p.MutedForeground)
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
	})
}

// bpClearDataDialog is the confirm.
func (a *App) bpClearDataDialog(c *ui.Context, p *theme.Palette) {
	b := a.bpS()
	open := b.dataClr != nil
	var e bpEnv
	if open {
		e = *b.dataClr
	}
	cvDialog(c, p, "bp-clear-data-dlg", &b.dataClrP, open, func() { b.dataClr = nil }, func() {
		ui.Column(c).FillWidth().Padding(19.5).Gap(13).Children(func() {
			ui.Text(c, strings.ReplaceAll(i18n.T("artifactsUi.clearBrowsingDataTitle", "Clear browsing data of “{{name}}”?"), "{{name}}", e.Name)).
				FontSize(textBody).FontWeight(600).TextColor(p.Foreground)
			ui.Text(c, i18n.T("artifactsUi.clearBrowsingDataDesc", "Sign-ins, cookies, cache and site data the built-in browser stored in this environment will be erased, and its open tabs will reload. This cannot be undone.")).
				FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(6.5).Children(func() {
				if a.bpOutlineText(c.Key("bp-clr-cancel"), p, i18n.T("common.cancel", "Cancel")).Clicked() {
					b.dataClr = nil
				}
				if mgBtn(c.Key("bp-clr-ok"), p, btnOpt{V: btnDestructive, Label: i18n.T("artifactsUi.clearBrowsingDataConfirm", "Clear")}).Clicked() && open {
					a.bpClearData(e.ID)
					b.dataClr = nil
				}
			})
		})
	})
}

// bpClearData erases envID's stored data off the frame (ClearData waits on
// the main thread), then reloads that environment's open tabs.
func (a *App) bpClearData(envID string) {
	b := a.bpS()
	if a.win == nil || !mygo.WebViewAvailable() {
		return // no app running (tests): there is no session store to clear
	}
	sess := a.bpSession(envID)
	b.dataClearing = true
	go func() {
		err := sess.ClearData(mygo.SiteDataAll)
		a.update(func() {
			b.dataClearing = false
			if err != nil {
				a.pushToast(toastError, i18n.T("artifactsUi.clearBrowsingDataFailed", "Could not clear browsing data"), err.Error())
				return
			}
			for _, w := range b.ws {
				for _, t := range w.tabs {
					if t.envID == envID && t.view != nil {
						a.bpReloadTab(w, t)
					}
				}
			}
			a.showSuccess(i18n.T("artifactsUi.clearBrowsingDataDone", "Browsing data cleared"), "")
		})
	}()
}
