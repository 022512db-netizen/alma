package nupdate

import (
	"os"
	"os/exec"
)

// One staged update at a time (Discord: humorce). Each Install starts a
// helper that waits for the app to exit and then swaps its update in. A
// second download (0.4.1601 staged, Later, then 0.4.1602) used to leave
// both helpers waiting: when the app quit they raced to move the same
// bundle aside, one moved it while the other found it gone, and the app
// was left un-updated and not reopened. The newer update now supersedes
// the one before it: that helper is stopped and its folder removed (a
// helper whose folder is gone cannot move the app anywhere), and a
// version that is already staged is not downloaded again.

// hd1AlreadyStaged reports whether version is the update already waiting
// to be swapped in, its folder still there.
func (u *Updater) hd1AlreadyStaged(version string) bool {
	u.mu.Lock()
	work, v := u.staged, u.stagedVersion
	u.mu.Unlock()
	if work == "" || v != version {
		return false
	}
	_, err := os.Stat(work)
	return err == nil
}

// hd1Stage records work (its helper cmd started) as the staged update and
// retires the one staged before it.
func (u *Updater) hd1Stage(work, version string, cmd *exec.Cmd) {
	u.mu.Lock()
	oldWork, oldHelper := u.staged, u.helper
	u.staged, u.stagedVersion, u.helper = work, version, cmd.Process
	u.mu.Unlock()
	if oldHelper != nil {
		oldHelper.Kill() // its cmd.Wait goroutine reaps it
	}
	if oldWork != "" && oldWork != work {
		os.RemoveAll(oldWork)
	}
}

// hd1StagedDir is the staged update's work dir ("" when none), which a
// newer download leaves alone until it replaces it (cleanStale).
func (u *Updater) hd1StagedDir() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.staged
}
