package ghstatus

// G307: libuv's search_path on Windows, for spawn('gh') without a shell.
// Unless NoDefaultCurrentDirectoryInExePath is set, the spawn's cwd comes
// first, then each non-empty PATH entry. In each, gh.com and then gh.exe
// are tried (a name without an extension is never tried bare, and PATHEXT
// is not read); the first whose attributes do not mark a directory is
// started. Go defers where it would have to reproduce libuv's joins of a
// relative entry with the cwd, and PATH with quotes in it.

import (
	"os"
	"runtime"
	"strings"
)

// LookGhIn is lookGh for a spawn whose cwd is dir.
func LookGhIn(dir string) (path string, found, ok bool) {
	if runtime.GOOS == "windows" {
		if os.Getenv("ALMA_NODE_WIN_GH") == "1" {
			return "", false, false
		}
		return LookWinIn("gh", dir)
	}
	return lookGh()
}

// LookWinIn is libuv's Windows search for spawn(name) without a shell
// and with cwd dir (G309: git for the workspace PR routes too). name has
// no extension. ok=false: a lookup Go does not reproduce.
func LookWinIn(name, dir string) (path string, found, ok bool) {
	_, noCwd := os.LookupEnv("NoDefaultCurrentDirectoryInExePath")
	return winLook(name, dir, os.Getenv("PATH"), !noCwd, notDir)
}

// winAbsDir is a directory libuv uses without the cwd: X:\ or X:/ ahead,
// or a UNC \\ ahead.
func winAbsDir(d string) bool {
	if len(d) <= 2 {
		return false
	}
	if (d[0] == '\\' || d[0] == '/') && (d[1] == '\\' || d[1] == '/') {
		return true
	}
	c := d[0] | 0x20
	return d[1] == ':' && (d[2] == '\\' || d[2] == '/') && c >= 'a' && c <= 'z'
}

func winLookGh(cwd, pathEnv string, withCwd bool, exists func(string) bool) (string, bool, bool) {
	return winLook("gh", cwd, pathEnv, withCwd, exists)
}

func winLook(name, cwd, pathEnv string, withCwd bool, exists func(string) bool) (string, bool, bool) {
	if strings.ContainsAny(pathEnv, `"'`) || strings.ContainsRune(pathEnv+cwd, 0) {
		return "", false, false
	}
	var dirs []string
	if withCwd {
		if !winAbsDir(cwd) {
			return "", false, false
		}
		dirs = append(dirs, cwd)
	}
	for _, d := range strings.Split(pathEnv, ";") {
		if d == "" {
			continue
		}
		if !winAbsDir(d) || d[len(d)-1] == ':' {
			return "", false, false
		}
		dirs = append(dirs, d)
	}
	for _, d := range dirs {
		if c := d[len(d)-1]; c != '\\' && c != '/' {
			d += `\`
		}
		for _, ext := range []string{".com", ".exe"} {
			if p := d + name + ext; exists(p) {
				return p, true, true
			}
		}
	}
	return "", false, true
}
