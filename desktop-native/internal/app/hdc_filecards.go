package app

// The files an agent hands over in its reply — the PDF it exported, the
// sheet it filled in — show under the reply as cards that open them, as
// a file `alma send file` sends shows in Alma's own chat. Source files a
// reply cites stay links in its text.

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdcLoosePath is whether s reads as a whole absolute path, whatever its
// name has in it (spaces, Chinese, brackets): the ones hdcCodePathRe, made
// for source paths, leaves out.
func hdcLoosePath(s string) bool {
	if len(s) < 3 || len(s) > 1024 || strings.ContainsAny(s, "\n`<>|*?\"") || strings.Contains(s, "://") {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") {
		return !strings.HasSuffix(s, "/")
	}
	return runtime.GOOS == "windows" && len(s) > 3 && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// hdcBarePath is the path a line of a reply is, when it is nothing else
// (perhaps a list item, perhaps ending in a full stop); "" when it is not.
func hdcBarePath(line string) string {
	t := strings.TrimSpace(line)
	for _, pre := range []string{"- ", "* ", "+ "} {
		t = strings.TrimPrefix(t, pre)
	}
	t = strings.TrimRight(t, " 。.,，:：;；")
	if hdcLoosePath(t) {
		return t
	}
	return ""
}

// hdcDeliverable is whether abs is a file handed to the user, not a
// source file the reply cites: a document, sheet, deck, archive, media,
// or a text file outside the agent's folder.
func hdcDeliverable(abs, cwd string) bool {
	switch msgFileKind(abs) {
	case "pdf", "artifactDocument", "spreadsheet", "presentation", "folder", "notebook":
		return true
	case "image":
		return false // shown as a picture already
	case "document", "html", "json", "yaml", "toml":
		_, in := c1ArtRelPath(abs, cwd)
		return !in
	case "file":
		switch msgExt(abs) {
		case "mp4", "mov", "m4v", "webm", "mkv", "mp3", "m4a", "wav", "aac", "flac", "ogg", "opus",
			"dmg", "pkg", "apk", "aab", "ipa", "exe", "msi", "deb", "rpm", "appimage",
			"epub", "key", "pages", "numbers", "odt", "ods", "odp", "sketch", "fig", "psd", "ai", "eps":
			return true
		}
	}
	return false
}

type hdcCardsE struct {
	files []string
	at    time.Time
}

var (
	hdcCardsMu sync.Mutex
	hdcCardsM  = map[string]hdcCardsE{}
)

// hdcReplyFiles is the files a reply in cwd hands over. Kept per reply; a
// reply that names none is read again after a few seconds, as the agent
// may be about to write the file.
func hdcReplyFiles(text, cwd, home string) []string {
	if cwd == "" || !strings.Contains(text, "/") {
		return nil
	}
	key := cwd + "\x00" + text
	hdcCardsMu.Lock()
	e, ok := hdcCardsM[key]
	hdcCardsMu.Unlock()
	if ok && (len(e.files) > 0 || time.Since(e.at) < 5*time.Second) {
		return e.files
	}
	var files []string
	for _, abs := range outReplyLinks(text, cwd, home) {
		if hdcDeliverable(abs, cwd) {
			files = append(files, abs)
		}
	}
	hdcCardsMu.Lock()
	if len(hdcCardsM) > 400 {
		hdcCardsM = map[string]hdcCardsE{}
	}
	hdcCardsM[key] = hdcCardsE{files, time.Now()}
	hdcCardsMu.Unlock()
	return files
}

// hdcFileCards puts the cards of the files a reply hands over under it.
func (a *App) hdcFileCards(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, text string) {
	if ps.sel == nil || ps.sel.Remote {
		return
	}
	files := hdcReplyFiles(text, ps.sel.Pane.Cwd, hdcHome())
	if len(files) == 0 {
		return
	}
	ui.Column(c.Key("hdc-files")).Gap(6.5).FillWidth().MaxWidth(440).Margin(3.25, 0, 0, 0).Children(func() {
		for _, abs := range files {
			ui.Column(c.Key(abs)).FillWidth().Children(func() { a.hdcFileCard(c, p, abs) })
		}
	})
}

// hdcFileCard is one file's card: a click opens it in its app.
func (a *App) hdcFileCard(c *ui.Context, p *theme.Palette, abs string) {
	title := filepath.Base(abs)
	kind := msgFileKind(abs)
	sub := filepath.Dir(abs)
	if home := hdcHome(); home != "" && strings.HasPrefix(sub, home+string(filepath.Separator)) {
		sub = "~" + sub[len(home):]
	}
	if ext := strings.ToUpper(msgExt(abs)); ext != "" {
		switch kind {
		case "artifactDocument", "document", "pdf":
			sub = i18n.T("chat.endResource.documentFileType", "Document · {{extension}}", "extension", ext)
		case "spreadsheet":
			sub = i18n.T("chat.endResource.spreadsheetFileType", "Spreadsheet · {{extension}}", "extension", ext)
		case "presentation":
			sub = i18n.T("chat.endResource.presentationFileType", "Slides · {{extension}}", "extension", ext)
		case "folder":
			sub = i18n.T("chat.endResource.archiveFileType", "Archive · {{extension}}", "extension", ext)
		}
	}
	open := func() {
		if mygo.App.IsReady() {
			_ = a.rcOpenPath(abs)
		}
	}
	reveal := func() {
		if mygo.App.IsReady() {
			a.rcReveal(abs)
		}
	}
	revealLabel := i18n.T("chat.endResource.revealInFolder", "Show in Finder")
	if runtime.GOOS != "darwin" {
		revealLabel = i18n.T("chat.endResource.revealInExplorer", "Show in File Explorer")
	}
	a.w5CardShell(c, p, func() { ui.Image(c, msgFileIcon(kind)).Size(18, 18) }, title, abs, nil, sub,
		i18n.T("chat.endResource.openResource", "Open {{filename}}", "filename", title), open, reveal, revealLabel,
		func(mn *ui.Menu) {
			if mn.Item(i18n.T("chat.endResource.openInApp", "Open in default app")).Chosen() {
				open()
			}
			if mn.Item(revealLabel).Chosen() {
				reveal()
			}
			mn.Separator()
			if mn.Item(i18n.T("chat.endResource.copyPath", "Copy path")).Chosen() {
				c.WriteClipboard(abs)
			}
		})
}
