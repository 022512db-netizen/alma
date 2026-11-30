package app

import (
	"os"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A file a reply names (inline code tsMdOptions made a link, or a link
// to a file) has a menu of its own on right-click, as the end-of-turn
// file cards do: preview it in the sidebar, show it in Finder, copy its
// path. Before, the right-click fell through to the message's Reply/Copy
// menu and the file was a click away from the dock only (Discord: Sloan).

// tsFileRefRevealHook, set by tests, takes the path Reveal would show.
var tsFileRefRevealHook func(string)

// tsFileRefLink is the file url names for the link menu: an
// alma-fileref: target's text, or a link's file (mxFileLinkPath).
func tsFileRefLink(url string) (string, bool) {
	if raw, ok := strings.CutPrefix(url, tsFileRefScheme); ok {
		return raw, strings.TrimSpace(raw) != ""
	}
	l := strings.ToLower(strings.TrimSpace(url))
	if l == "" || brWebLink(url) || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "mailto:") {
		return "", false
	}
	raw := mxFileLinkPath(url)
	return raw, raw != ""
}

// tsFileRefMenu is the link menu's items for a file reference, false for
// any other link.
func (a *App) tsFileRefMenu(url string) ([]ui.LinkMenuItem, bool) {
	raw, ok := tsFileRefLink(url)
	if !ok {
		return nil, false
	}
	reveal := i18n.T("chat.endResource.revealInFolder", "Show in Finder")
	if runtime.GOOS != "darwin" {
		reveal = i18n.T("chat.endResource.revealInExplorer", "Show in File Explorer")
	}
	return []ui.LinkMenuItem{
		{Label: i18n.T("chat.endResource.reviewInSidebar", "Preview in sidebar"), Run: func() { a.update(func() { a.tsOpenFileRef(raw) }) }},
		{Label: reveal, Run: func() { a.update(func() { a.tsRevealFileRef(raw) }) }},
		{Label: i18n.T("chat.endResource.copyPath", "Copy path"), Run: func() { brLinkCopy(a.tsFileRefAbs(raw)) }},
	}, true
}

// tsFileRefAbs is the full path raw names: the workspace's file the tree
// resolves it to, or raw itself (its :line dropped) joined to the
// workspace when it is relative.
func (a *App) tsFileRefAbs(raw string) string {
	s := a.artS()
	p := tsResolveFileRef(raw, s.files.tree, s.wsPath)
	if p == "" {
		p = strings.TrimSpace(raw)
		if m := tsLineSuffix.FindStringIndex(p); m != nil {
			p = p[:m[0]]
		}
		p = strings.TrimPrefix(p, "./")
	}
	if tsAbsolute.MatchString(strings.ReplaceAll(p, `\`, "/")) || s.wsPath == "" {
		return p
	}
	return rcJoin(s.wsPath, p)
}

// tsRevealFileRef shows the file raw names in Finder / File Explorer: a
// remote chat's or remote herdr pane's as its fetched copy (artSide).
func (a *App) tsRevealFileRef(raw string) {
	s := a.artS()
	p := a.tsFileRefAbs(raw)
	if tsFileRefRevealHook != nil {
		tsFileRefRevealHook(p)
		return
	}
	if !mygo.App.IsReady() || p == "" {
		return
	}
	sd := a.artSide(s)
	if !sd.remote {
		if _, err := os.Stat(p); err != nil {
			a.showError(i18n.T("chat.fileReference.notFound", "{{name}} is not in this workspace", "name", strings.TrimSpace(raw)))
			return
		}
	}
	a.sideReveal(sd, p)
}
