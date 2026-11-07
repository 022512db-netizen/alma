package nupdate

import (
	"errors"
	"os"
	"path/filepath"
)

// Install on quit, as origin's electron/auto-updater.ts has it
// (autoInstallOnAppQuit = true): an update that was downloaded and
// verified is installed silently when the app quits, without starting it
// again, whether or not "Restart to update" was clicked.
//
// Every install kind's helper is started once the download is verified
// and waits for this process to exit; it reopens the app only when
// MarkRelaunch ("Restart to update") asked for it. When it may install
// differs per platform, as with electron-updater:
//
//   - macOS (MacUpdater hands the update to Squirrel.Mac, whose ShipIt
//     installs it whenever the app terminates): on any exit.
//   - Windows (NsisUpdater: the installer `--updated /S`, no --force-run)
//     and Linux (AppImageUpdater, DebUpdater, RpmUpdater): from the app's
//     `quit` event only. A crash, a kill or the end of the Windows session
//     (Electron emits no quit then) installs nothing; the helper drops the
//     staged update, and the next check offers it again.
//
// The helper tells the two apart by files in its work dir: ge1GateFile,
// written when the update is staged on Windows and Linux, makes it wait
// for ge1QuitFile (MarkQuit, written while the app quits normally) or
// "relaunch" (MarkRelaunch).
const (
	ge1GateFile = "on-quit-only"
	ge1QuitFile = "quit"
)

// Ge1InstallOnQuitOnly reports whether an update staged on goos installs
// only when the app quits normally (else on any exit).
func Ge1InstallOnQuitOnly(goos string) bool { return goos != "darwin" }

// Ge1OnExit is what a helper does once the app has exited: install the
// update, and then reopen the app. gated is ge1GateFile, quit MarkQuit's
// file and relaunch MarkRelaunch's. The helper scripts implement it
// (update.go, k2_kinds.go, x4_pkg.go).
func Ge1OnExit(gated, quit, relaunch bool) (install, reopen bool) {
	if gated && !quit && !relaunch {
		return false, false
	}
	return true, relaunch
}

// ge1Arm writes the gate file into a work dir before its helper starts.
func ge1Arm(c *Config, work string) error {
	if !Ge1InstallOnQuitOnly(c.GOOS) {
		return nil
	}
	return os.WriteFile(filepath.Join(work, ge1GateFile), nil, 0o644)
}

// MarkQuit tells the helper of the staged update that the app is quitting
// normally, so it installs the update once the app has exited (without
// reopening it, unless MarkRelaunch asked for that). The app calls it from
// its quit sequence.
func (u *Updater) MarkQuit() error {
	u.mu.Lock()
	work := u.staged
	u.mu.Unlock()
	if work == "" {
		return errors.New("nupdate: no update staged")
	}
	return os.WriteFile(filepath.Join(work, ge1QuitFile), nil, 0o644)
}
