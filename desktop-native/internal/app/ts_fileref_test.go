package app

import "testing"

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
