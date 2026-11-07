package app

// ga1: origin c9091daf, a file link under a hidden folder opens.

import "strings"

// ga1HiddenUnshown is a path under a hidden folder (or a hidden file) while
// the explorer hides them: a link opened it from a fresh tree read with the
// hidden files, so its absence from the explorer's tree is not its removal
// (origin marks the file missing on the watcher's unlink only).
func ga1HiddenUnshown(s *artState, path string) bool {
	if s.wsHidden {
		return false
	}
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, ".") && seg != "." && seg != ".." {
			return true
		}
	}
	return false
}
