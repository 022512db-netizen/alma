package app

import "testing"

func TestArtPathPair(t *testing.T) {
	for _, tc := range []struct{ root, path, rel, abs string }{
		{"/w/repo", "src/a.go", "src/a.go", "/w/repo/src/a.go"},
		{"/w/repo/", "src/a.go", "src/a.go", "/w/repo/src/a.go"},
		{"/w/repo", "/w/repo/src/a.go", "src/a.go", "/w/repo/src/a.go"},
		{"/w/repo", "/elsewhere/b.go", "/elsewhere/b.go", "/elsewhere/b.go"},
		{"/w/repo", "/w/repo2/b.go", "/w/repo2/b.go", "/w/repo2/b.go"},
		{`C:\w\repo`, `C:\w\repo\src\a.go`, "src/a.go", `C:\w\repo\src\a.go`},
		{`C:\w\repo`, "src/a.go", "src/a.go", `C:\w\repo\src\a.go`},
		{"", "src/a.go", "src/a.go", "src/a.go"},
	} {
		if rel, abs := artPathPair(tc.root, tc.path); rel != tc.rel || abs != tc.abs {
			t.Errorf("%q %q: %q %q", tc.root, tc.path, rel, abs)
		}
	}
}
