package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// artPathMenu is the right-click menu of a file row in Changes, a commit's
// file list and this chat's changes: the file's path, relative and absolute,
// to paste to an agent (Discord: Ray).
func artPathMenu(c *ui.Context, m *ui.Menu, s *artState, path string) {
	rel, abs := artPathPair(s.wsPath, path)
	if m.Item(i18n.T("fileExplorer.contextMenu.copyRelativePath", "Copy Relative Path")).Chosen() {
		c.WriteClipboard(rel)
	}
	if m.Item(i18n.T("fileExplorer.contextMenu.copyAbsolutePath", "Copy Absolute Path")).Chosen() {
		c.WriteClipboard(abs)
	}
}

// artPathPair is path relative to root and absolute; git gives a relative
// path, a chat's changes may give either.
func artPathPair(root, path string) (rel, abs string) {
	if artIsAbs(path) {
		r := strings.TrimRight(root, `/\`)
		if r != "" && len(path) > len(r) && strings.EqualFold(path[:len(r)], r) && (path[len(r)] == '/' || path[len(r)] == '\\') {
			return strings.ReplaceAll(path[len(r)+1:], `\`, "/"), path
		}
		return path, path
	}
	if root == "" {
		return path, path
	}
	return path, artAbsPath(root, path)
}

func artIsAbs(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) || (len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
}
