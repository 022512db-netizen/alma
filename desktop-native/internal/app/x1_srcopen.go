package app

// "Open in sidebar" (ThreadResourcesButton openInSidebar) tells a
// directory from a file by the workspace's loaded file tree
// (isTreeDirectory), not the local disk: a remote or SSH workspace's
// paths are not on this machine. The path is made workspace-relative as
// workspaceRelativePath.ts does: separators normalized, a trailing one
// dropped, Windows and UNC paths compared case-insensitively.

import "strings"

// x1WorkspaceRel is workspaceRelativePath: abs relative to ws ('/'
// separated, "" for the root itself), false when abs is outside it.
func x1WorkspaceRel(abs, ws string) (string, bool) {
	if abs == "" || ws == "" {
		return "", false
	}
	norm := func(p string) string { return strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/") }
	win := func(p string) bool {
		return strings.HasPrefix(p, "//") || len(p) >= 3 && p[1] == ':' && p[2] == '/' &&
			(p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
	}
	a, base := norm(abs), norm(ws)
	if base == "" {
		return "", false
	}
	if c1ArtHasDotDot(a) {
		a = c1ArtCleanAbs(a) // "<ws>/../x" lies outside ws
	}
	ac, bc := a, base
	if win(a) && win(base) {
		ac, bc = strings.ToLower(a), strings.ToLower(base)
	}
	if ac == bc {
		return "", true
	}
	if strings.HasPrefix(ac, bc+"/") {
		return a[len(base)+1:], true
	}
	return "", false
}

// x1TreeDir is isTreeDirectory: rel names a directory in the loaded tree.
func x1TreeDir(s *artState, rel string) bool {
	if rel == "" {
		return true
	}
	n := artFindNode(s.files.tree, rel)
	return n != nil && n.Type == "directory"
}
