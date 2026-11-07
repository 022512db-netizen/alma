package app

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// main.ts before-quit: `app.willQuit` plugin and shell hooks run once per
// quit attempt. The first pass defers the quit and asks the server to run
// the hooks (POST /api/hooks/app-will-quit, bounded to 3s there as
// APP_WILL_QUIT_HOOK_TIMEOUT_MS is); a hook that sets output.cancel keeps
// the app running, otherwise the quit is issued again and falls through.
// A server without the route (or none at all) never holds the quit up
// beyond c3QuitTimeout.

const c3QuitTimeout = 4 * time.Second

type c3QuitState struct {
	mu      sync.Mutex
	settled bool // hooks ran: the next quit goes through
	running bool
}

var c3Quit c3QuitState

// c3QuitBegin is the before-quit decision: true defers the quit and starts
// the hooks.
func (s *c3QuitState) begin() (deferQuit, start bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled {
		return false, false
	}
	if s.running {
		return true, false
	}
	s.running = true
	return true, true
}

// end records the hooks' answer; true issues the quit again.
func (s *c3QuitState) end(r api.C3WillQuit, err error) (quit bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	if err == nil && r.Cancel {
		return false
	}
	s.settled = true
	return true
}

// c3WillQuitHooks installs the before-quit pass (SetupSystem).
func (a *App) c3WillQuitHooks() {
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		cl := a.client
		if cl == nil {
			return
		}
		deferQuit, start := c3Quit.begin()
		if !deferQuit {
			return
		}
		e.PreventDefault()
		if !start {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), c3QuitTimeout)
			r, err := cl.C3AppWillQuit(ctx)
			cancel()
			if err != nil {
				log.Printf("[Plugins] app.willQuit hooks: %v; quitting anyway", err)
			}
			if !c3Quit.end(r, err) {
				log.Printf("[Plugins] Quit cancelled by an app.willQuit hook")
				a.update(func() { a.menus.sys.quitting = false })
				return
			}
			mygo.App.Quit()
		}()
	})
}
