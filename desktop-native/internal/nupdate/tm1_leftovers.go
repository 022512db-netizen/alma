package nupdate

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An installed update's folder used to outlive it on Windows (Discord:
// tom): the helper removed it right after the installer exited, while the
// installer's exe was still held (the image unmapping a moment late, an
// antivirus scan), the removal failed quietly and a ~200 MB
// .Alma.update-N\alma-next.exe stayed next to the install, one per update.
// The helpers now retry the removal, and the app clears what an earlier
// update left behind when it starts.

// leftoverAge is how old an update folder must be before it counts as
// left behind: a helper that just relaunched the app may still be
// removing its own.
const leftoverAge = 10 * time.Minute

// CleanLeftovers removes the work folders of earlier updates (swapped in,
// failed, or never run) next to the installed app, keeping the one staged
// now. Run once at launch.
func (u *Updater) CleanLeftovers() {
	c := u.Config
	if c == nil || c.Target == "" {
		return
	}
	u.mu.Lock()
	keep := u.staged
	u.mu.Unlock()
	dirs := []string{filepath.Dir(c.Target)}
	if root, err := ad1WorkRoot(); err == nil && root != "" {
		dirs = append(dirs, root)
	}
	if u.CacheDir != "" {
		dirs = append(dirs, u.CacheDir) // k2WorkParent: an installer's work folder
	}
	prefixes := []string{"." + filepath.Base(c.Target) + ".update-", ".alma-package.update-"}
	for _, d := range dirs {
		removeOld(d, prefixes, leftoverAge, keep)
	}
}

// removeOld removes the entries of parent named with one of prefixes and
// last changed more than age ago, except keep.
func removeOld(parent string, prefixes []string, age time.Duration, keep string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		named := false
		for _, p := range prefixes {
			if strings.HasPrefix(e.Name(), p) {
				named = true
				break
			}
		}
		path := filepath.Join(parent, e.Name())
		if !named || path == keep {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > age {
			os.RemoveAll(path)
		}
	}
}
