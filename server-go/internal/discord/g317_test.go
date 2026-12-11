package discord

import (
	"runtime"
	"testing"
)

// G317: the attachment's name is path.basename, path.win32's on Windows.
func TestG317NodeBasename(t *testing.T) {
	win := runtime.GOOS == "windows"
	pick := func(posix, windows string) string {
		if win {
			return windows
		}
		return posix
	}
	for in, want := range map[string]string{
		"/a/b.png":       "b.png",
		"/a/b.png/":      "b.png",
		`C:\x\a b.png`:   pick(`C:\x\a b.png`, "a b.png"),
		`C:/x/a.png\`:    pick(`a.png\`, "a.png"),
		"C:a.png":        pick("C:a.png", "a.png"),
		`\\srv\sh\f.txt`: pick(`\\srv\sh\f.txt`, "f.txt"),
		"/":              "",
	} {
		if got := nodeBasename(in); got != want {
			t.Errorf("nodeBasename(%q) = %q, want %q", in, got, want)
		}
	}
}
