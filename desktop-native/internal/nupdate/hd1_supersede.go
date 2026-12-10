package nupdate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// The app checks on while an update waits (app/upd_latest.go), so a newer
// download can finish while the app quits into the one staged before.
// Once MarkRelaunch or MarkQuit has told that helper to install, it is the
// one that runs: a newer update staged then is discarded, its helper
// stopped and its folder removed (Install's cleanup), rather than retiring
// the helper the quit counts on. Marking and staging take u.mu, so one
// always sees the other.

// hd1Mark writes the file that tells the staged update's helper to
// install it (relaunch, ge1QuitFile) and fixes that update as the one.
func (u *Updater) hd1Mark(name string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.staged == "" {
		return errors.New("nupdate: no update staged")
	}
	if err := os.WriteFile(filepath.Join(u.staged, name), nil, 0o644); err != nil {
		return err
	}
	u.marked = true
	return nil
}

// hd1Stage records work (its helper cmd started) as the staged update and
// retires the one staged before it, unless that one is marked to install:
// then work's helper is stopped and an error returned, and the caller
// removes work.
func (u *Updater) hd1Stage(work, version string, cmd *exec.Cmd) error {
	u.mu.Lock()
	if u.marked {
		u.mu.Unlock()
		cmd.Process.Kill() // its cmd.Wait goroutine reaps it
		return fmt.Errorf("nupdate: %s came too late: the app is quitting into the update staged before", version)
	}
	oldWork, oldHelper := u.staged, u.helper
	u.staged, u.stagedVersion, u.helper = work, version, cmd.Process
	u.mu.Unlock()
	if oldHelper != nil {
		oldHelper.Kill() // its cmd.Wait goroutine reaps it
	}
	if oldWork != "" && oldWork != work {
		os.RemoveAll(oldWork)
	}
	return nil
}

// hd1StagedDir is the staged update's work dir ("" when none), which a
// newer download leaves alone until it replaces it (cleanStale).
func (u *Updater) hd1StagedDir() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.staged
}
