package app

// Remote Browser, first cut: a link in a conversation on another computer
// opens in that computer's browser, where its sign-ins and its localhost
// are, and its Remote Screen shows just that browser window to drive from
// here. ⌘-click still opens it on this computer.

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtOpenLinkThere opens link on the computer of the conversation shown,
// when that is another computer; false leaves it to this one.
func (a *App) hdtOpenLinkThere(link string, mods ui.Modifiers) bool {
	if mods&ui.Super != 0 {
		return false
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	sel := a.hdcSelection()
	if sel == nil || !sel.Remote || sel.Store == nil || sel.Store.Backend == nil {
		return false
	}
	a.hdtOpenOnRemote(sel.HostID, sel.HostName, sel.Store.Backend, link)
	return true
}

// hdtOpenOnRemote opens link in host's browser and shows its window.
func (a *App) hdtOpenOnRemote(hostID, hostName string, b *herdr.Backend, link string) {
	a.hdtStartRemoteOpen(hostID, hostName, b, link)
	a.navigate(herdr.ScreenRoute(hostID))
}

// hdtStartRemoteOpen asks host to open link; its Remote Screen shows
// "Opening…" until the window is known, then that window alone.
func (a *App) hdtStartRemoteOpen(hostID, hostName string, b *herdr.Backend, link string) {
	s := a.hdt()
	s.remoteOpening[hostID] = link
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		win, err := b.OpenURL(ctx, link)
		a.update(func() {
			if s.remoteOpening[hostID] != link {
				return // another link since, or the page was left
			}
			delete(s.remoteOpening, hostID)
			if errors.Is(err, herdr.ErrOpenURLUnsupported) {
				// That computer's Alma is older: open it here, as before.
				openExternal(link)
				a.showToast(i18n.T("herdr.remoteBrowser.unsupported", "{{name}}'s Alma can't open links yet, so it opened here. Update Alma there.", "name", hostName))
				return
			}
			if err != nil {
				a.showError(i18n.T("herdr.remoteBrowser.failed", "Couldn't open the link on {{name}}: {{error}}", "name", hostName, "error", err.Error()))
				return
			}
			if win != nil {
				s.remoteWin[hostID] = win.ID
			} else {
				delete(s.remoteWin, hostID)
			}
		})
	}()
}

// hdtRemoteOpening is the Remote Screen page while the link opens there.
func (a *App) hdtRemoteOpening(c *ui.Context, p *theme.Palette, pane *hdtPane, link string, onBack func()) {
	site := link
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		site = u.Host
	}
	ui.Column(c).Fill().MinHeight(0).Children(func() {
		ui.Row(c).Height(39).Shrink(0).AlignItems(ui.Center).Gap(6.5).Padding(0, 18, 0, 14).Children(func() {
			back := hdtGhost(c, hdtIconChevronLeft, 26, 13, radiusMd, p.MutedForeground, p.Foreground, p.Muted, i18n.T("common.back", "Back"), false)
			if back.Clicked() {
				delete(a.hdt().remoteOpening, pane.HostID)
				if onBack != nil {
					onBack()
				}
			}
			ui.Row(c).MinWidth(0).AlignItems(ui.Center).Gap(6.5).Children(func() {
				ui.Text(c, pane.HostName).FontSize(13).LineHeight(16.25 / 13).TextColor(p.MutedForeground).Shrink(0).MaxLines(1)
				ui.Text(c, "/").FontSize(12).TextColor(p.MutedForeground.Alpha(0.5)).Shrink(0)
				ui.Text(c, site).FontSize(13).LineHeight(16.25 / 13).FontWeight(500).TextColor(p.Foreground).MaxLines(1).MinWidth(0)
			})
		})
		ui.Column(c).Grow(1).FillWidth().MinHeight(0).Justify(ui.Center).AlignItems(ui.Center).Gap(9.75).Children(func() {
			pjSpinner(c, 16.25, p.MutedForeground)
			ui.Text(c, i18n.T("herdr.remoteBrowser.opening", "Opening on {{name}}…", "name", pane.HostName)).FontSize(12.5).TextColor(p.MutedForeground)
		})
	})
}
