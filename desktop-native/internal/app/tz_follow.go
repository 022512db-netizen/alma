package app

import (
	"os"
	"runtime"
	"sync"
	"time"
)

// Message times follow a system time-zone change (after T3Code #32371).
// Go reads the zone once, at start, so a Mac that flew from Shanghai to
// San Francisco kept showing every timestamp — and "Today" — in Shanghai
// time until Alma was quit. The zone file is looked at now and then, and
// when it has changed the new zone becomes time.Local (on the UI thread,
// which draws every time) and the windows redraw.
//
// TZ set in the environment pins the zone, as it does for Go itself.
// Windows keeps its zone in the registry, which Go reads once and offers
// no way to read again; it is left as it was.

const tzFollowEvery = 30 * time.Second

var (
	tzFollowOnce sync.Once
	tzReadZone   = func() ([]byte, error) { return os.ReadFile("/etc/localtime") }
)

// tzStep compares the zone file with last; on a change it returns the new
// contents and the zone they describe.
func tzStep(last string) (string, *time.Location, bool) {
	b, err := tzReadZone()
	if err != nil || len(b) == 0 || string(b) == last {
		return last, nil, false
	}
	loc, err := time.LoadLocationFromTZData("Local", b)
	if err != nil {
		return last, nil, false
	}
	return string(b), loc, true
}

// tzFollow starts the watch, once per process.
func (a *App) tzFollow() {
	if runtime.GOOS == "windows" || os.Getenv("TZ") != "" {
		return
	}
	tzFollowOnce.Do(func() {
		last, _, _ := tzStep("")
		go func() {
			t := time.NewTicker(tzFollowEvery)
			defer t.Stop()
			for {
				select {
				case <-a.ctx.Done():
					return
				case <-t.C:
				}
				cur, loc, changed := tzStep(last)
				if !changed {
					continue
				}
				last = cur
				a.onUI(func() {
					time.Local = loc
					a.redrawAll()
				})
			}
		}()
	})
}
