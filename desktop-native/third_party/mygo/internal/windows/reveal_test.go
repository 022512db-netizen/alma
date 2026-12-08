//go:build windows && (amd64 || arm64)

package windows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectArgUsesBackslashes(t *testing.T) {
	for in, want := range map[string]string{
		`C:/Users/x/proj`:         `/select,"C:\Users\x\proj"`,
		`C:/Users/x/proj/`:        `/select,"C:\Users\x\proj"`,
		`C:\Users\x\proj\a/b.txt`: `/select,"C:\Users\x\proj\a\b.txt"`,
		`C:\Users\x\proj`:         `/select,"C:\Users\x\proj"`,
		`\\server/share/dir`:      `/select,"\\server\share\dir"`,
	} {
		if got := selectArg(in); got != want {
			t.Errorf("selectArg(%q) = %q, want %q", in, got, want)
		}
	}
}

// A folder, as a path or a file:// URL, opens through explorer.exe; a
// file, a missing path or a web link goes on to ShellExecute (X: @Cliper_M).
func TestLocalFolder(t *testing.T) {
	dir := t.TempDir()
	spaced := filepath.Join(dir, "my proj")
	if err := os.Mkdir(spaced, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(spaced, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fwd := filepath.ToSlash(spaced)
	for in, want := range map[string]string{
		spaced:                spaced,
		fwd:                   spaced,
		"file://" + spaced:    spaced,
		"file://" + fwd:       spaced,
		"file:///" + fwd:      spaced,
		"FILE://" + fwd + "/": spaced,
		"file:///" + strings.ReplaceAll(fwd, " ", "%20"): spaced,
		file:                       "",
		"file://" + file:           "",
		filepath.Join(dir, "gone"): "",
		"https://alma.now":         "",
		"":                         "",
	} {
		if got := localFolder(in); got != want {
			t.Errorf("localFolder(%q) = %q, want %q", in, got, want)
		}
	}
}
