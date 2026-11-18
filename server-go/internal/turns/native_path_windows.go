//go:build windows

package turns

// Workspace paths on win32: resolveWorkspacePath and relativeToWorkspace
// (tools/utils.ts) with Node's path.win32 -- `~` and `~/x` from the home
// directory, Git Bash's /d/x as D:\x, an absolute path cleaned, anything else
// joined onto the root; relative() compares case-insensitively and gives the
// absolute path for another drive. Spellings whose Node meaning rests on
// state Go does not share or on rules Go does not copy go to Node: a rooted
// path with no drive (\x: the Node process's current drive), C:x (that
// drive's current directory), UNC and device paths, a colon anywhere else,
// a name Win32 rewrites (trailing dot or space, CON/NUL/...), and a letter
// whose case rules differ between JS's toLowerCase and Go's EqualFold.
// Pinned by native_windows_test.go against native_windows.json, which Node
// writes on Windows (electron/tools/nativeWindows.go.test.ts).

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// nativeWindows: the win32 rules apply.
const nativeWindows = true

func (w *nativeWorkspace) resolve(target string) (string, error) {
	if w.remote != nil {
		return w.remoteResolve(target)
	}
	if jsTrim(target) == "" {
		return "", errNativeFallback
	}
	p := target
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errNativeFallback
		}
		p = filepath.Join(home, p[1:])
	}
	p = msysPathToWindows(p)
	if !winPlainPath(p) || !winPlainPath(w.root) || !filepath.IsAbs(w.root) {
		return "", errNativeFallback
	}
	var out string
	if winDriveAbs(p) {
		out = filepath.Clean(p)
	} else {
		out = filepath.Join(w.root, p)
	}
	if !winPlainPath(out) || !winCaseSafe(out) || !winCaseSafe(w.root) {
		return "", errNativeFallback
	}
	return out, nil
}

// rel is path.win32.relative(root, p) || '.': another drive gives p itself.
func (w *nativeWorkspace) rel(p string) string {
	if w.remote != nil {
		return w.remoteRel(p)
	}
	r, err := filepath.Rel(w.root, p)
	if err != nil {
		return p
	}
	if r == "" {
		return "."
	}
	return r
}

// msysPathToWindows is utils.ts's: /^\/([a-zA-Z])(?:\/(.*))?$/ (. stops at a
// line terminator) to X:\rest.
func msysPathToWindows(p string) string {
	if len(p) < 2 || p[0] != '/' || !isASCIILetter(p[1]) || len(p) > 2 && p[2] != '/' {
		return p
	}
	rest := ""
	if len(p) > 2 {
		rest = p[3:]
	}
	if strings.ContainsAny(rest, "\n\r\u2028\u2029") {
		return p
	}
	return strings.ToUpper(p[1:2]) + `:\` + strings.ReplaceAll(rest, "/", `\`)
}

func isASCIILetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

func isWinSep(c byte) bool { return c == '\\' || c == '/' }

// winDriveAbs: X:\ or X:/ (path.win32.isAbsolute with a drive).
func winDriveAbs(p string) bool {
	return len(p) >= 3 && isASCIILetter(p[0]) && p[1] == ':' && isWinSep(p[2])
}

// winReservedName: a DOS device name (CON, NUL, COM1, LPT¹...), which
// Win32 opens as the device.
func winReservedName(stem string) bool {
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if !strings.HasPrefix(stem, "COM") && !strings.HasPrefix(stem, "LPT") {
		return false
	}
	n := stem[3:]
	return len(n) == 1 && n[0] >= '0' && n[0] <= '9' || n == "\u00b9" || n == "\u00b2" || n == "\u00b3"
}

// winPlainPath: a relative path or one with a drive, whose meaning Node and
// Go agree on.
func winPlainPath(p string) bool {
	if p == "" || isWinSep(p[0]) || strings.ContainsRune(p, 0) || strings.ContainsAny(p, `*?"<>|`) {
		return false
	}
	rest := p
	if len(p) >= 2 && p[1] == ':' {
		if !winDriveAbs(p) {
			return false
		}
		rest = p[3:]
	}
	if strings.ContainsRune(rest, ':') {
		return false
	}
	for _, seg := range strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' }) {
		if seg == "." || seg == ".." {
			continue
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return false
		}
		stem, _, _ := strings.Cut(seg, ".")
		if winReservedName(strings.ToUpper(strings.TrimRight(stem, " "))) {
			return false
		}
	}
	return true
}

// winCaseSafe: every letter folds the same under JS's toLowerCase (Node's
// relative()) and Go's EqualFold (filepath.Rel): caseless, or one of an
// upper/lower pair. İ (two code units lowered), Σ/σ/ς, µ/μ, ſ/s, K/k/K and
// the like go to Node.
func winCaseSafe(s string) bool {
	for _, r := range s {
		if r < 0x80 {
			continue
		}
		if r == unicode.ReplacementChar {
			return false // not valid UTF-8 or a lone surrogate
		}
		if r == 0x130 {
			return false
		}
		f := unicode.SimpleFold(r)
		if f == r {
			continue
		}
		if unicode.SimpleFold(f) != r || unicode.ToLower(f) != unicode.ToLower(r) {
			return false
		}
	}
	return true
}
