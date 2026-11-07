package app

import (
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/yetone/alma/desktop-native/internal/nupdate"
)

// Install on quit (origin electron/auto-updater.ts, autoInstallOnAppQuit =
// true): once an update is downloaded and verified, quitting Alma installs
// it silently without starting it again. The native updater's helper is
// already waiting for this process to exit; on Windows and Linux it
// installs only when told the quit was a normal one, as electron-updater
// does from the app's `quit` event (nupdate/ge1_onquit.go). A normal quit
// is one that went through the whole quit sequence (before-quit, windows
// closed, will-quit); the end of the Windows session stops the loop
// without it, as Electron emits no quit then.

// ge1QuitState follows one quit sequence: will-quit seen since the last
// before-quit.
type ge1QuitState struct {
	mu       sync.Mutex
	graceful bool
}

func (s *ge1QuitState) beforeQuit() { s.mu.Lock(); s.graceful = false; s.mu.Unlock() }
func (s *ge1QuitState) willQuit()   { s.mu.Lock(); s.graceful = true; s.mu.Unlock() }

// quit runs once the loop has stopped: a normal quit with an update
// staged tells its helper to install it.
func (s *ge1QuitState) quit(u ge1Stager) bool {
	s.mu.Lock()
	graceful := s.graceful
	s.mu.Unlock()
	if !graceful || u == nil || !u.Staged() {
		return false
	}
	if err := u.MarkQuit(); err != nil {
		log.Printf("updater: %v", err)
		return false
	}
	return true
}

type ge1Stager interface {
	Staged() bool
	MarkQuit() error
	MarkRelaunch() error
}

var (
	ge1WatchOnce sync.Once
	ge1Quit      ge1QuitState
)

// ge1WatchQuit follows the app's quit sequence from the first staged
// update on (pkgUpdate.Install).
func ge1WatchQuit() {
	ge1WatchOnce.Do(func() {
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { ge1Quit.beforeQuit() })
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { ge1Quit.willQuit() })
		mygo.App.OnQuit(func() {
			if u := pkgNativeUpdater(); u != nil {
				ge1Quit.quit(u)
			}
		})
	})
}

// ge1RelaunchStaged is relaunchAlma (app.relaunch + app.quit) while an
// update is staged: the helper installs it and then opens the new
// version, where relaunching this one would start the old app while the
// helper replaces it.
func ge1RelaunchStaged(u ge1Stager, quit func()) bool {
	if u == nil || !u.Staged() {
		return false
	}
	if err := u.MarkRelaunch(); err != nil {
		log.Printf("updater: %v", err)
		return false
	}
	quit()
	return true
}

var _ ge1Stager = (*nupdate.Updater)(nil)
