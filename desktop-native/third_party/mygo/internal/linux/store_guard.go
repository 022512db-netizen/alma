//go:build linux && (amd64 || arm64)

package linux

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Opening a persistent store can take the whole app down: WebKit starts
// or reaches a network process for it, and a spawn or handshake that fails
// there ends in g_error / a GLib assertion — abort(), with no error to
// return (alma-releases#548). The preflight (spawn_preflight.go) catches
// what can be seen beforehand; on Ubuntu 26.04 with WebKitGTK 2.52 the
// abort still came with every check passing, and since the app opens the
// store by itself some seconds after launch (the web search's scrape),
// every relaunch died the same way, half a minute in.
//
// So the open is fenced: a marker is written before the WebKit calls and
// removed after them. A marker found at the next open means the last run
// died inside them, and stores are refused — with an error the caller can
// live with — for storeGuardHold, after which one more try is made (a
// WebKit update may have fixed it). At most one abort, then, never a loop.

const (
	storeGuardName = ".opening-store"
	storeGuardHold = 3 * 24 * time.Hour
)

// storeGuard fences the opening of a store whose sessions live in dir.
type storeGuard struct {
	path string
	now  func() time.Time
}

func newStoreGuard(dir string) storeGuard {
	return storeGuard{path: filepath.Join(dir, storeGuardName), now: time.Now}
}

// enter returns an error when an earlier open died inside the fence, and
// otherwise writes the marker. A marker it cannot write is no reason to
// refuse the store.
func (g storeGuard) enter() error {
	if b, err := os.ReadFile(g.path); err == nil {
		at, pid := parseStoreGuard(string(b))
		if at.IsZero() {
			if fi, err := os.Stat(g.path); err == nil {
				at = fi.ModTime()
			}
		}
		if pid == os.Getpid() {
			// This run's own marker: an open of it is still in progress
			// or ended without leaving (a panic); not a crash.
		} else if age := g.now().Sub(at); age < storeGuardHold && age > -time.Hour {
			return fmt.Errorf("WebKit aborted the app while opening a session store at %s, so session stores stay off until %s (remove %s to try again)",
				at.Format(time.RFC3339), at.Add(storeGuardHold).Format(time.RFC3339), g.path)
		}
	}
	if err := os.MkdirAll(filepath.Dir(g.path), 0o700); err != nil {
		return nil
	}
	tmp := g.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	_, werr := fmt.Fprintf(f, "%d %d\n", g.now().Unix(), os.Getpid())
	serr := f.Sync() // the abort comes next, if it comes
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return nil
	}
	_ = os.Rename(tmp, g.path)
	return nil
}

// leave removes the marker: the open came through.
func (g storeGuard) leave() { _ = os.Remove(g.path) }

func parseStoreGuard(s string) (time.Time, int) {
	f := strings.Fields(s)
	if len(f) < 2 {
		return time.Time{}, 0
	}
	sec, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil {
		return time.Time{}, 0
	}
	pid, _ := strconv.Atoi(f[1])
	return time.Unix(sec, 0), pid
}
