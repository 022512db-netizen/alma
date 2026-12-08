package app

import "testing"

// Rebuilding the user bubble's markdown options (a theme switch, a density
// change) starts CodeLink afresh: it used to wrap the wrapper of the build
// before, one level a rebuild, until a code span ran 140k calls deep and
// the thread list froze (Discord: cgyy).
func TestUserOptionsRebuildDoesNotNestCodeLink(t *testing.T) {
	a := &App{}
	o := a.mzUserOptions(paletteLight)
	stale := false
	o.CodeLink = func(string) (string, string) { stale = true; return "", "" }
	for i := 0; i < 50; i++ {
		p := paletteLight
		if i%2 == 0 {
			p = paletteDark
		}
		o = a.mzUserOptions(p)
	}
	o.CodeLink("not a path at all")
	if stale {
		t.Fatal("a rebuild kept the CodeLink of the build before and wrapped it")
	}
	if dest, _ := o.CodeLink("/Users/me/notes.md"); dest == "" {
		t.Fatal("a backticked path is no longer a link")
	}
}
