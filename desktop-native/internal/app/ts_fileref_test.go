package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestTsLooksLikeFilePathDomain: inline code naming a site is no file
// reference by shape (Discord: sukkk), a file name still is.
func TestTsLooksLikeFilePathDomain(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"course.educg.net", false},
		{"www.example.com", false},
		{"alma.now", false},
		{"example.com:8080", false},
		{"github.com/yetone/alma", false},
		{"src/app/main.go", true},
		{"README.md", true},
		{"setup.py", true},
		{"foo.config.js", true},
		{"lib/net/conn.rs:12", true},
		{"Makefile.in", true},
		{"logo.cc", true},
		{"docs/site.net/index.html", true},
	} {
		if got := tsLooksLikeFilePath(c.in); got != c.want {
			t.Errorf("tsLooksLikeFilePath(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestTsResolveFileRefIndex: the tree index answers as the walk it
// replaced did (Discord: Sloan), exact, unique suffix, folded and
// ambiguous alike.
func TestTsResolveFileRefIndex(t *testing.T) {
	f := func(p string) *api.ArtFileNode { return &api.ArtFileNode{Name: p, Path: p, Type: "file"} }
	tree := []*api.ArtFileNode{
		{Name: "src", Path: "src", Type: "directory", Children: []*api.ArtFileNode{
			f("src/main.go"), f("src/util/Util.java"), f("src/a/x.ts"), f(`src\win\Name.cs`),
		}},
		{Name: "lib", Path: "lib", Type: "directory", Children: []*api.ArtFileNode{f("lib/a/x.ts")}},
		f("README.md"), f("Café.txt"),
	}
	for in, want := range map[string]string{
		"src/main.go":    "src/main.go",
		"main.go":        "src/main.go",
		"util/Util.java": "src/util/Util.java",
		"util/util.JAVA": "src/util/Util.java",
		"x.ts":           "", // two of them
		"a/x.ts":         "",
		"lib/a/x.ts":     "lib/a/x.ts",
		"README.md":      "README.md",
		"Name.cs":        "src/win/Name.cs",
		"nope.go":        "",
		"ain.go":         "", // not at a "/"
		"src/main.go:12": "src/main.go",
		"./src/main.go":  "src/main.go",
	} {
		if got := tsResolveFileRef(in, tree, "/ws"); got != want {
			t.Errorf("tsResolveFileRef(%q) = %q, want %q", in, got, want)
		}
	}
}
