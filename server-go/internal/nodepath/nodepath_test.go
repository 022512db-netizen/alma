package nodepath

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestIsAbs: path.win32.isAbsolute and path.posix.isAbsolute, checked on
// every OS (the win32 rules are plain string rules).
func TestIsAbs(t *testing.T) {
	for _, c := range []struct {
		p            string
		win32, posix bool
	}{
		{"", false, false},
		{"/", true, true},
		{"/x", true, true},
		{`\`, true, false},
		{`\x\y`, true, false},
		{`\\server\share\x`, true, false},
		{`//server/share/x`, true, true},
		{`C:\x`, true, false},
		{`C:/x`, true, false},
		{`c:\`, true, false},
		{`z:/`, true, false},
		{`C:`, false, false},
		{`C:x`, false, false},
		{`1:\x`, false, false},
		{`CC:\x`, false, false},
		{`:\x`, false, false},
		{`x`, false, false},
		{`./x`, false, false},
		{`..\x`, false, false},
		{` /x`, false, false},
	} {
		if got := isAbsWin32(c.p); got != c.win32 {
			t.Errorf("win32 isAbsolute(%q) = %v, want %v", c.p, got, c.win32)
		}
		if got := isAbsPosix(c.p); got != c.posix {
			t.Errorf("posix isAbsolute(%q) = %v, want %v", c.p, got, c.posix)
		}
		want := c.posix
		if runtime.GOOS == "windows" {
			want = c.win32
		}
		if got := IsAbs(c.p); got != want {
			t.Errorf("IsAbs(%q) = %v, want %v", c.p, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	if runtime.GOOS != "windows" {
		for p, want := range map[string]string{"/a/b/": "/a/b", "/a/./b/../c": "/a/c", "/": "/", "//a//b": "/a/b"} {
			if got := Resolve(p); got != want {
				t.Errorf("Resolve(%q) = %q, want %q", p, got, want)
			}
		}
		return
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(wd)
	for p, want := range map[string]string{`\a\b\`: vol + `\a\b`, `/a/./b/../c`: vol + `\a\c`, `C:/a/b/`: `C:\a\b`, `\\srv\share\x\..\y`: `\\srv\share\y`} {
		if got := Resolve(p); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", p, got, want)
		}
	}
}
