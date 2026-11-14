package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mxOpenHTTP is useOpenHttpLink: an http(s) link in chat content opens
// in the dock's browser (a tab of the workspace's strip, origin "user";
// the dock opens on its Browser tab), unless chat.openLinksInApp is
// false or Cmd/Ctrl is held, which open the system browser.
func (a *App) mxOpenHTTP(u string, mods ui.Modifiers) {
	if a.settingAt("chat.openLinksInApp") == false || mods&(ui.Super|ui.Ctrl) != 0 || a.win == nil {
		openExternal(u)
		return
	}
	a.brOpenInDock(u)
}

// brOpenInDock opens u in the dock's browser, a tab of the workspace's
// strip, the dock on its Browser tab.
func (a *App) brOpenInDock(u string) {
	w := a.bpWorkspace(a.artS().wsID)
	t := a.bpOpenURL(w, u, "user")
	a.artOpen(artTabPreview)
	a.bpEnsureView(w, t)
}

// mxMdOptions routes the reply's and its thinking's Markdown links as
// response.tsx's link renderer does: http(s) through mxOpenHTTP, with
// Cmd/Ctrl-click forcing the system browser, mailto to the system; a
// #heading link scrolls to its heading in the message (left to the
// view); other schemes do nothing.
func (a *App) mxMdOptions(p *theme.Palette, s *msgUIState) {
	_ = p
	on := func(u string, mods ui.Modifiers) bool {
		low := strings.ToLower(strings.TrimSpace(u))
		switch {
		case strings.HasPrefix(low, "#"):
			return false
		case strings.HasPrefix(low, "http://"), strings.HasPrefix(low, "https://"):
			a.mxOpenHTTP(strings.TrimSpace(u), mods)
		case strings.HasPrefix(low, "mailto:"):
			openExternal(strings.TrimSpace(u))
		}
		return true
	}
	s.prose.OnLink, s.think.OnLink = nil, nil
	s.prose.OnLinkClick, s.think.OnLinkClick = on, on
}

// mxFaviconAnyStatus reports a favicon source whose error answers still
// carry an image an <img> shows: Google's s2 service.
func mxFaviconAnyStatus(u string) bool {
	return strings.HasPrefix(u, "https://www.google.com/s2/favicons")
}
