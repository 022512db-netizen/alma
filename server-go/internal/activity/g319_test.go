package activity

import (
	"runtime"
	"testing"
)

// G319: path.win32's containment (every OS) and which paths the route
// takes as written.
func TestG319WinWithin(t *testing.T) {
	for _, c := range []struct {
		root, target string
		want         bool
	}{
		{`C:\rec`, `C:\rec`, true},
		{`C:\rec`, `c:\REC\a.png`, true},
		{`C:\rec`, `C:\rec-evil\a.png`, false},
		{`C:\rec`, `C:\re`, false},
		{`C:\rec`, `D:\rec\a.png`, false},
		{`C:\`, `c:\x\y`, true},
		{`C:\`, `D:\x`, false},
		{`\\srv\share\rec`, `\\SRV\share\rec\a.png`, true},
	} {
		if got := winWithin(c.root, c.target); got != c.want {
			t.Errorf("%q %q: %v", c.root, c.target, got)
		}
	}
	for p, want := range map[string]bool{`C:\Users\张三\a.png`: true, `C:\x\Straße`: true, `C:\İ`: false, `C:\é`: false} {
		if winCased(p) != want {
			t.Errorf("cased %q", p)
		}
	}
	abs := map[string][2]bool{ // POSIX, Windows
		"/a":      {true, false},
		`C:\a`:    {false, true},
		"c:/a":    {false, true},
		"C:":      {false, false},
		"C:a":     {false, false},
		`\a`:      {false, false},
		`\\s\h\a`: {false, false},
		"1:/a":    {false, false},
	}
	i := 0
	if runtime.GOOS == "windows" {
		i = 1
	}
	for p, want := range abs {
		if nodeAbs(p) != want[i] {
			t.Errorf("abs %q", p)
		}
	}
}
