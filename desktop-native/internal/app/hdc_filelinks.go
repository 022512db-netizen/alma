package app

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// File links in an agent's chat, after T3Code's file links: a path the
// agent writes, in code (`src/pages/Chat.tsx:42`) or as a Markdown link
// ([Chat.tsx](src/pages/Chat.tsx#L42), Claude Code's own form), opens in
// the editor chosen in Settings, at its line where the editor takes one.
// Only a file that is there, on this computer, becomes a link.

// hdcFileScheme marks a link made from a path in code.
const hdcFileScheme = "alma-file:"

// hdcCodePathRe is code that reads as a path: a folder or a name with an
// extension, then perhaps :line and :column.
var hdcCodePathRe = regexp.MustCompile(`^(~?[\w@.+-]*(?:/[\w@.+-]+)+|[\w@+-][\w@.+-]*\.[A-Za-z][A-Za-z0-9]{0,7})(?::(\d+)(?::(\d+))?)?$`)

// hdcInlineCodeRe is a one-backtick code span.
var hdcInlineCodeRe = regexp.MustCompile("`([^`\n]+)`")

// hdcSplitLoc splits path:line:col or path#L42 into its parts.
func hdcSplitLoc(s string) (path string, line, col int) {
	if i := strings.LastIndex(s, "#L"); i >= 0 {
		rest := s[i+2:]
		if j := strings.IndexAny(rest, "-C"); j >= 0 {
			rest = rest[:j]
		}
		if n, err := strconv.Atoi(rest); err == nil {
			return s[:i], n, 0
		}
		return s[:i], 0, 0
	}
	if m := hdcCodePathRe.FindStringSubmatch(s); m != nil {
		line, _ = strconv.Atoi(m[2])
		col, _ = strconv.Atoi(m[3])
		return m[1], line, col
	}
	return s, 0, 0
}

// hdcResolvePath is where path is on this computer, for a chat in cwd.
func hdcResolvePath(path, cwd, home string) string {
	switch {
	case path == "":
		return ""
	case strings.HasPrefix(path, "~/"):
		if home == "" {
			return ""
		}
		return filepath.Join(home, path[2:])
	case filepath.IsAbs(path):
		return filepath.Clean(path)
	case cwd == "":
		return ""
	}
	return filepath.Join(cwd, path)
}

var (
	hdcFileMu     sync.Mutex
	hdcFileExist  = map[string]bool{}
	hdcFileMissed = map[string]time.Time{}
	hdcLinkedMu   sync.Mutex
	hdcLinked     = map[string]hdcLinkedText{}
)

// hdcIsFile reports whether path is a file here. A file found stays found;
// one missing is asked again after a few seconds, as the agent may be
// about to write it.
var hdcIsFile = func(path string) bool {
	hdcFileMu.Lock()
	defer hdcFileMu.Unlock()
	if hdcFileExist[path] {
		return true
	}
	if at, ok := hdcFileMissed[path]; ok && time.Since(at) < 5*time.Second {
		return false
	}
	fi, err := os.Stat(path)
	if err == nil && !fi.IsDir() {
		hdcFileExist[path] = true
		delete(hdcFileMissed, path)
		return true
	}
	hdcFileMissed[path] = time.Now()
	return false
}

// hdcReplyLinked is hdcLinkFilePaths for a reply as it is shown. The
// result is kept; one where a path named no file is made again after a
// few seconds, as the agent may be about to write it.
func hdcReplyLinked(text, cwd, home string) string {
	if cwd == "" || !strings.ContainsAny(text, "`/") {
		return text
	}
	key := cwd + "\x00" + text
	hdcLinkedMu.Lock()
	e, ok := hdcLinked[key]
	hdcLinkedMu.Unlock()
	if ok && (!e.missed || time.Since(e.at) < 5*time.Second) {
		return e.out
	}
	out, missed := hdcLinkFilePaths(text, cwd, home)
	hdcLinkedMu.Lock()
	if len(hdcLinked) > 400 {
		hdcLinked = map[string]hdcLinkedText{}
	}
	hdcLinked[key] = hdcLinkedText{out, missed, time.Now()}
	hdcLinkedMu.Unlock()
	return out
}

type hdcLinkedText struct {
	out    string
	missed bool
	at     time.Time
}

// hdcLinkFilePaths makes the paths in code in an agent's reply links,
// those of files that are here; code blocks stay as they are. missed
// is whether a path named no file.
func hdcLinkFilePaths(text, cwd, home string) (out string, missed bool) {
	if cwd == "" || !strings.ContainsAny(text, "`/") {
		return text, false
	}
	lines := strings.SplitAfter(text, "\n")
	fence := ""
	for i, line := range lines {
		t := strings.TrimLeft(line, " ")
		if fence != "" {
			if mdFenceCloses(t, fence) {
				fence = ""
			}
			continue
		}
		if fence = mdFenceOpen(t); fence != "" { // md_fence.go
			continue
		}
		if !strings.ContainsAny(line, "`/") {
			continue
		}
		lines[i] = hdcLinkBarePaths(line, cwd, home)
		lines[i] = hdcInlineCodeRe.ReplaceAllStringFunc(lines[i], func(span string) string {
			code := span[1 : len(span)-1]
			if !hdcCodePathRe.MatchString(code) && !hdcLoosePath(code) {
				return span
			}
			p, _, _ := hdcSplitLoc(code)
			abs := hdcResolvePath(p, cwd, home)
			if abs == "" || !hdcIsFile(abs) {
				missed = missed || abs != ""
				return span
			}
			return "[" + span + "](<" + hdcFileScheme + url.PathEscape(code) + ">)"
		})
	}
	return strings.Join(lines, ""), missed
}

// hdcKeepRe is what a bare path is not looked for in: code, a Markdown
// link, an autolink, a web address.
var hdcKeepRe = regexp.MustCompile("`[^`\n]+`|\\[[^\\]\n]*\\]\\([^)\n]*\\)|<[^>\n]+>|[A-Za-z][A-Za-z0-9+.-]*://\\S+")

// hdcBarePathRe is an absolute path written as plain text: at the start,
// or after a space or an opening mark.
var hdcBarePathRe = regexp.MustCompile(`(?:^|[\s(（:：，、])(~?/[^\s` + "`" + `<>()\[\]{}"'，。；、！？）」》*|]+)`)

// hdcLinkBarePaths links the absolute paths a line names as plain text,
// those of files that are here (Discord: edc, a picture's path on its own
// line that a click did nothing on). The path keeps its look: its Markdown
// characters are escaped, not put in code.
func hdcLinkBarePaths(line, cwd, home string) string {
	if !strings.Contains(line, "/") {
		return line
	}
	var b strings.Builder
	last := 0
	plain := func(seg string) {
		locs := hdcBarePathRe.FindAllStringSubmatchIndex(seg, -1)
		at := 0
		for _, l := range locs {
			p := strings.TrimRight(seg[l[2]:l[3]], ".,:;!?")
			if strings.HasPrefix(strings.TrimPrefix(p, "~"), "//") {
				continue
			}
			abs := hdcResolvePath(p, cwd, home)
			if abs == "" || !hdcIsFile(abs) {
				continue
			}
			b.WriteString(seg[at:l[2]])
			b.WriteString("[" + hdcMDEscape(p) + "](<" + hdcFileScheme + url.PathEscape(p) + ">)")
			at = l[2] + len(p)
		}
		b.WriteString(seg[at:])
	}
	for _, k := range hdcKeepRe.FindAllStringIndex(line, -1) {
		plain(line[last:k[0]])
		b.WriteString(line[k[0]:k[1]])
		last = k[1]
	}
	plain(line[last:])
	return b.String()
}

// hdcMDEscape escapes what Markdown would read in a path.
func hdcMDEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\_*[]~", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// hdcFileLinkPath is the file a link in an agent's chat names, with its
// line and column, or "" for a link to elsewhere (the web, a heading).
func hdcFileLinkPath(link, cwd, home string) (abs string, line, col int) {
	switch {
	case strings.HasPrefix(link, hdcFileScheme):
		s, err := url.PathUnescape(strings.TrimPrefix(link, hdcFileScheme))
		if err != nil {
			return "", 0, 0
		}
		link = s
	case strings.HasPrefix(link, "file://"):
		u, err := url.Parse(link)
		if err != nil {
			return "", 0, 0
		}
		link = u.Path
		if u.Fragment != "" {
			link += "#" + u.Fragment
		}
	case strings.HasPrefix(link, "#") || strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:"):
		return "", 0, 0
	default:
		if s, err := url.PathUnescape(link); err == nil {
			link = s
		}
	}
	p, line, col := hdcSplitLoc(link)
	abs = hdcResolvePath(p, cwd, home)
	if abs == "" || !hdcIsFile(abs) {
		return "", 0, 0
	}
	return abs, line, col
}

// edOpenAt opens path at line in the editor id, where the editor takes a
// line; otherwise as edOpen.
var edOpenAt = func(id, path string, line, col int) error {
	argv, u := edAtCommand(runtime.GOOS, id, path, line, col)
	switch {
	case len(argv) > 0:
		return edRun(argv[0], argv[1:]...)
	case u != "":
		return edShellOpen(u)
	}
	return edOpen(id, path)
}

// edShellOpen opens a URL with the system: ShellExecute on Windows, no
// cmd.exe (tests replace it).
var edShellOpen = func(u string) error {
	if !mygo.App.IsReady() {
		return nil
	}
	return mygo.Shell.OpenExternal(u)
}

// edAtCommand is how path opens at line in the editor id on goos: a
// program and its arguments, or else a URL the system opens; neither when
// there is no line or the editor takes none (edOpen then).
//
//   - macOS: the editor's URL (vscode://file/…:42), through open, as before;
//   - Windows and Linux: the editor's own program with --goto (Zed and
//     Sublime Text read path:line themselves). On Windows that is Code.exe,
//     not code.cmd (edProgram), and never `cmd /c start <url>`: cmd.exe
//     flashed a console window at each click (X: @Xezn_w), and VS Code
//     asks before opening a file a vscode:// URL names. The URL is left
//     only for an editor whose program isn't found, opened by ShellExecute.
func edAtCommand(goos, id, path string, line, col int) (argv []string, u string) {
	if line <= 0 || id == edFiles {
		return nil, ""
	}
	loc := path + ":" + strconv.Itoa(line)
	if col > 0 {
		loc += ":" + strconv.Itoa(col)
	}
	scheme := map[string]string{"vscode": "vscode", "cursor": "cursor", "windsurf": "windsurf", "vscode-insiders": "vscode-insiders"}[id]
	if goos == "darwin" {
		if scheme == "" {
			return nil, ""
		}
		return []string{"open", scheme + "://file" + filepath.ToSlash(loc)}, ""
	}
	var e edApp
	for _, x := range edApps {
		if x.id == id {
			e = x
		}
	}
	switch id {
	case "zed", "sublime":
		if p := edProgram(goos, e); p != "" {
			return []string{p, loc}, ""
		}
		return nil, ""
	}
	if scheme == "" {
		return nil, ""
	}
	if p := edProgram(goos, e); p != "" {
		return []string{p, "--goto", loc}, ""
	}
	if goos == "windows" {
		return nil, scheme + "://file/" + strings.ReplaceAll(loc, `\`, "/")
	}
	return nil, ""
}

// hdcPreviewsInDock is whether a file an agent linked is one to look at
// rather than edit: a picture, a Markdown note, a page or a PDF. Those
// open in the dock's preview, as Alma's own chat opens them; code and
// anything else still goes to the editor, at its line (Discord: Lifesign).
func hdcPreviewsInDock(abs string) bool {
	if _, kind := outKind(abs); kind == 1 {
		return true
	}
	return artIsMarkdown(abs) || artIsHTML(abs) || artExt(abs) == "pdf"
}

// hdcOpenFileLink opens a link in an agent's chat that names a file here,
// reporting whether it was one. A chat on another computer has its files
// there: its links are left to the browser. Code goes to the editor; a
// document, sheet, deck or media file to its own app (hdcOpensInApp), and
// so does every file when no editor is here; a program is shown in its
// folder. Cmd/Ctrl-click always takes the file to the editor. Right-click
// offers the rest (hdc_linkmenu.go).
func (a *App) hdcOpenFileLink(link string, mods ui.Modifiers) bool {
	sel := a.hdcSelection()
	if sel == nil || sel.Remote {
		return false
	}
	home := hdcHome()
	abs, line, col := hdcFileLinkPath(link, sel.Pane.Cwd, home)
	if abs == "" {
		if strings.HasPrefix(link, hdcFileScheme) {
			a.showToast(i18n.T("herdr.chat.fileGone", "That file isn't there anymore"))
			return true
		}
		return false
	}
	id, _ := a.edFavorite()
	if mods&(ui.Super|ui.Ctrl) == 0 {
		switch {
		case hdcPreviewsInDock(abs):
			a.artOpenChatFile(abs)
			return true
		case hdcRunsWhenOpened(abs): // never run by a click
			fileReveal(abs)
			return true
		case hdcOpensInApp(abs) || id == edFiles: // a document, or no editor here
			a.fileOpenDefault(abs)
			return true
		}
	}
	if err := edOpenAt(id, abs, line, col); err != nil {
		a.showError(err.Error())
	}
	return true
}

var hdcHomeDir = sync.OnceValue(func() string { h, _ := os.UserHomeDir(); return h })

// hdcHome is this computer's home folder.
func hdcHome() string { return hdcHomeDir() }
