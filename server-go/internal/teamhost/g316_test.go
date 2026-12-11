package teamhost

import (
	"os"
	"strings"
	"testing"
)

// G316: os.userInfo().username, on Windows too: the account name alone.
func TestG316OSUserName(t *testing.T) {
	name, err := osUserName()
	if err != nil || name == "" || strings.Contains(name, `\`) {
		t.Fatalf("%q %v", name, err)
	}
}

// name === path.basename(name), with path.win32 on Windows.
func TestG316PlainBase(t *testing.T) {
	win := os.PathSeparator == '\\'
	for name, want := range map[string]bool{
		"a b.png": true, "a/b.png": false, "a.png/": false,
		`a\b.png`: !win, `..\x.png`: !win, "C:x.png": !win, "c:": !win,
		"ab:c.png": true, "1:x.png": true, "x": true,
	} {
		if plainBase(name) != want {
			t.Errorf("plainBase(%q) != %v", name, want)
		}
	}
}
