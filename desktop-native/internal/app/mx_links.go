package app

import (
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// mxOpenHTTP: an http(s) link in chat content opens in the system
// browser. With chat.openLinksInApp turned on it opens in the dock's
// browser instead (a tab of the workspace's strip, origin "user"; the
// dock opens on its Browser tab), Cmd/Ctrl still giving the system's.
// Either way the right-click menu offers both (brLinkMenu).
func (a *App) mxOpenHTTP(u string, mods ui.Modifiers) {
	if a.settingAt("chat.openLinksInApp") != true || mods&(ui.Super|ui.Ctrl) != 0 || a.win == nil {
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
// view); a link naming a file opens it in the dock's Files tab
// (mxFileLinkPath); other schemes do nothing.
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
		default:
			if path := mxFileLinkPath(u); path != "" {
				a.tsOpenFileRef(path) // ts_fileref.go: the dock's Files tab, PDFs included
			}
		}
		return true
	}
	s.prose.OnLink, s.think.OnLink = nil, nil
	s.prose.OnLinkClick, s.think.OnLinkClick = on, on
}

// mxFileLinkPath is the file a Markdown link names, as T3Code opens such
// links in its file viewer (#37064): a file:// URL's path, or a path with
// no scheme that looks like a file (src/app.ts, ./notes.md:12, /tmp/a.pdf),
// a #L12 fragment dropped; "" for anything else.
func mxFileLinkPath(u string) string {
	u = strings.TrimSpace(u)
	if rest, ok := strings.CutPrefix(u, "file://"); ok {
		if i := strings.IndexByte(rest, '/'); i > 0 { // file://host/path
			rest = rest[i:]
		}
		if len(rest) > 3 && rest[0] == '/' && rest[2] == ':' { // file:///C:/x
			rest = rest[1:]
		}
		if p, err := url.PathUnescape(rest); err == nil {
			rest = p
		}
		return rest
	}
	if i := strings.IndexByte(u, '#'); i >= 0 {
		u = u[:i]
	}
	if i := strings.Index(u, "://"); i >= 0 {
		return "" // another scheme
	}
	if i := strings.IndexByte(u, ':'); i > 1 && !tsLineSuffix.MatchString(u[i:]) {
		return "" // javascript:, tel:, …; a drive letter or :line stays
	}
	if p, err := url.PathUnescape(u); err == nil {
		u = p
	}
	if !tsLooksLikeFilePath(u) {
		return ""
	}
	return u
}

// mxFaviconAnyStatus reports a favicon source whose error answers still
// carry an image an <img> shows: Google's s2 service.
func mxFaviconAnyStatus(u string) bool {
	return strings.HasPrefix(u, "https://www.google.com/s2/favicons")
}
