package main

import (
	"os"

	"github.com/yetone/alma/desktop-native/internal/nupdate"
)

// ge1SelfTestQuit ends `--self-test --update` the way a normal quit ends
// the app, so the staged update installs once this process exits (on
// Windows and Linux the helper installs only after a normal quit).
// ALMA_SELFTEST_NO_QUIT=1 exits as a crash would instead: nothing installs
// there.
func ge1SelfTestQuit(u *nupdate.Updater) bool {
	if os.Getenv("ALMA_SELFTEST_NO_QUIT") != "" || !u.Staged() {
		return false
	}
	return u.MarkQuit() == nil
}
