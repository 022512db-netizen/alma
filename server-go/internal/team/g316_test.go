package team

import (
	"os"
	"testing"
)

// send's dotfile check splits on path.sep: on Windows the backslash too.
func TestG316ContainsDotFile(t *testing.T) {
	win := os.PathSeparator == '\\'
	for p, want := range map[string]bool{
		"/d/gallery_cache/a.png": false, "/d/.x/a.png": true, "/d/./a.png": false,
		`C:\d\.x\a.png`: win, `C:\d\gallery_cache\a.png`: false, `C:\d/.x/a.png`: true,
	} {
		if containsDotFile(p) != want {
			t.Errorf("containsDotFile(%q) != %v", p, want)
		}
	}
}
