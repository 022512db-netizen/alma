package afterturn

// G304: finalizeTurn's end resources on Windows, where
// end-resource-extractor.ts's path.join and path.resolve are path.win32's
// and os.homedir() is USERPROFILE (libuv reads it first, as
// os.UserHomeDir does). Kill switch: ALMA_NODE_WIN_END_RESOURCES=1.

import (
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/nodepath"
)

// winEndResourcesOK reports whether Go can run the step on Windows: the
// workspace path and the home dir resolve without Node's cwd, so every
// candidate does too, short of a drive-relative path on another drive
// (winResolveCandidate).
func winEndResourcesOK(workspacePath string) bool {
	if os.Getenv("ALMA_NODE_WIN_END_RESOURCES") == "1" {
		return false
	}
	if workspacePath != "" {
		if _, ok := nodepath.Win32Resolve(workspacePath); !ok {
			return false
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	_, ok := nodepath.Win32Resolve(home)
	return ok
}

// winResolveCandidate is the candidate loop's expandHome and
// path.resolve(workspacePath, p) under path.win32. ok is false only for a
// path like D:x on a drive other than the workspace's, which Node resolves
// against that drive's own cwd (the =D: variable); Go skips it, as Node
// almost always does when the file is not there.
func winResolveCandidate(p, home, workspacePath string) (string, bool) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		j, ok := winJoinNormalize(home, p[1:])
		if !ok {
			return "", false
		}
		p = j
	}
	if !probablyAbsolute(p) && workspacePath != "" {
		return nodepath.Win32Resolve(workspacePath, p)
	}
	return p, true
}

// winJoinNormalize is path.win32.join(a, b) for an a Win32Resolve takes:
// path.win32.normalize of a\b, which is its resolve plus the trailing
// separator normalize keeps.
func winJoinNormalize(a, b string) (string, bool) {
	joined := a
	if b != "" {
		joined = a + `\` + b
	}
	r, ok := nodepath.Win32Resolve(joined)
	if !ok {
		return "", false
	}
	if n := len(joined); n > 0 && (joined[n-1] == '\\' || joined[n-1] == '/') && !strings.HasSuffix(r, `\`) {
		r += `\`
	}
	return r, true
}
