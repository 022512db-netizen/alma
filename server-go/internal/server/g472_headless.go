package server

// G472: whether this computer has a desktop at all. On a Linux server or in
// a container nobody is signed in to one, and Remote Desktop there can only
// say so; /api/health carries it (`display: false`) and the desktop and the
// phones leave Remote Desktop out for that computer (Discord: Kayphoon).

import (
	"runtime"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/linuxscreen"
)

// headlessEvery is how long an answer holds: someone may sign in to a
// desktop, or out of it, while the server runs.
const headlessEvery = time.Minute

// headless is /api/health's Headless: nil but on Linux, where alone a
// computer may have no desktop.
func (s *Server) headless() func() bool {
	if runtime.GOOS != "linux" {
		return nil
	}
	reach := hostLinuxReach()
	c := &headlessCheck{now: time.Now, look: func() bool {
		if s.Capture != nil {
			return linuxHasDesktop(s.Capture, reach)
		}
		return linuxHasDesktop(nil, reach)
	}}
	c.headless() // looked for now, so the first phone to ask is told
	return c.headless
}

// linuxHasDesktop is whether OpenLinuxScreen would find a session to show:
// the server's own display, the native app's, or this user's.
func linuxHasDesktop(c linuxRoutes, r linuxReach) bool {
	if r.Getenv("WAYLAND_DISPLAY") != "" || r.Getenv("DISPLAY") != "" {
		return true
	}
	var native map[string]string
	if c != nil {
		if c.HasHost() {
			return true
		}
		native = c.Session()
	}
	return linuxscreen.FindLinuxSession(r.Getenv, r.Probe(), native) != nil
}

// headlessCheck asks look off the request: loginctl may take seconds on a
// busy computer, and /api/health is what says the server is up.
type headlessCheck struct {
	look func() bool // it has a desktop
	now  func() time.Time

	mu      sync.Mutex
	at      time.Time
	looking bool
	known   bool
	desktop bool
}

func (c *headlessCheck) headless() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.looking && (!c.known || c.now().Sub(c.at) >= headlessEvery) {
		c.looking = true
		go func() {
			has := c.look()
			c.mu.Lock()
			c.looking, c.known, c.desktop, c.at = false, true, has, c.now()
			c.mu.Unlock()
		}()
	}
	return c.known && !c.desktop
}
