package server

// G245: the parker. A lazy Node woken for one need (a plugin provider, a
// route Go hands back, a bridge call) stayed up for the rest of the run.
// G235–G244 made a park safe (parkNode: the child stops, each handover
// comes back to Go); now a Node nothing has used for parkIdleAfter is
// parked, unless something still needs it:
//
//   - a request forwarded to it is still open (an SSE stream, a long poll);
//   - a thread has a generation running or a send waiting for its prepare
//     (genreg: either owner, a Go turn may still call Node);
//   - a task record Node's agent runs (tasks.Mirror.NodeRuns);
//   - the window-capture host is Node's (capturehost.NodeOwned);
//   - what would start Node at a launch (lazyBootNeed: enabled plugins that
//     are not dormant, services in the settings, the team, a recorder in
//     Node, self-update, loops or sends or cron Node holds, herdr Core...).
//
// The first park waits parkIdleAfter (5 min) of no use, each later one
// twice the one before, up to 20 min. It was 10 min up to 80: a Node
// woken once stayed 200–495 MB for most of an hour (Discord: royce).
//
// Use is a forwarded request or a bridge call (proxyDemand, bridgeDemand)
// and every need (wake reasons). The native app's power feed (a POST every
// few seconds) and health probes are not use: the next child gets the
// power state from Go (G238b). Nor is a plugin list read Go keeps an
// answer for (G252). Calls Node makes to Go are not use either:
// what Node does on its own is one of the holds above.
//
// Each hold is logged once when it changes ("[GoLazy] Node kept up: ...").
// Kill switch ALMA_NODE_NO_PARK=1.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/server-go/internal/proxy"
)

// parkIdleAfter is how long Node goes unused before its first park; each
// park doubles the wait for the next, up to four times (parkWindow), so a
// need that comes back now and then does not start Node over and over.
var parkIdleAfter = 5 * time.Minute

// parkMaxDoublings caps the doubling: 5, 10, then 20 min.
const parkMaxDoublings = 2

// parkWindow is how long Node goes unused before this park.
func (s *Server) parkWindow() time.Duration {
	return parkWindowAfter(s.Child.Parks())
}

// parkWindowAfter is the wait before the park that follows parks parks.
func parkWindowAfter(parks int) time.Duration {
	return parkIdleAfter << min(max(parks, 0), parkMaxDoublings)
}

// parkEvery is how often the parker looks.
var parkEvery = time.Minute

// parkBootNeed is what a launch would start Node for ("" nothing); tests
// stand in for it.
var parkBootNeed = func(s *Server, ctx context.Context) string {
	db := s.DB()
	if db == nil || s.Settings == nil {
		return "database or settings not open"
	}
	return s.lazyBootNeed(context.WithValue(ctx, parkQuiet{}, true), db)
}

// parkQuiet marks the parker's lazyBootNeed calls (no per-check logs).
type parkQuiet struct{}

// parkState is the parker's clock and counters.
type parkState struct {
	last     atomic.Int64 // unix nanos of the last use (0: none yet)
	inflight atomic.Int64 // forwarded requests not answered yet

	mu   sync.Mutex
	why  string // the last use
	held string // the hold last logged
}

// parkNotUse: needs that are not use (the reason as proxyDemand names it).
func parkNotUse(reason string) bool {
	return reason == "proxy POST /api/native-power" || reason == "proxy GET /api/health"
}

// parkPollNotUse: passive polling routes Go serves when Node is idle (so
// forwarding them while Node happens to be awake must not reset the park
// clock; any real Node work is held by parkHold, and an actual wake carries
// a "(why)" suffix and still counts as use).
func parkPollNotUse(reason string) bool {
	path, ok := strings.CutPrefix(reason, "proxy GET ")
	if !ok || strings.Contains(path, " ") {
		return false
	}
	if rest, ok := strings.CutPrefix(path, "/api/threads/"); ok {
		if id, ok := strings.CutSuffix(rest, "/run-status"); ok && id != "" && !strings.Contains(id, "/") {
			return lazyIdleOn("RUNSTATUS")
		}
	}
	if lazyIdleOn("BOARDS") {
		if path == "/api/herdr/swarm" || path == "/api/herdr/swarms" {
			return true
		}
		if id, ok := strings.CutPrefix(path, "/api/boards/by-pane/"); ok && id != "" && !strings.Contains(id, "/") {
			return true
		}
	}
	return false
}

// parkUse records a use of Node now.
func (s *Server) parkUse(reason string) {
	if parkNotUse(reason) || parkPollNotUse(reason) || s.parkPluginListRead(reason) || parkStateFeed(reason) { // G252
		return
	}
	s.park.last.Store(time.Now().UnixNano())
	s.park.mu.Lock()
	s.park.why = reason
	s.park.mu.Unlock()
}

// parkTrack is the proxy's Track: a forwarded request holds Node until its
// answer is done. WebSocket upgrades do not: their clients reconnect to Go
// after a park (the plugin host's socket, G46).
func (s *Server) parkTrack(r *http.Request) func() {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil
	}
	reason := "proxy " + r.Method + " " + proxy.TracePath(r.URL.Path)
	if parkNotUse(reason) {
		return nil
	}
	s.park.inflight.Add(1)
	return func() {
		s.park.inflight.Add(-1)
		s.parkUse(reason)
	}
}

// parkHold names what keeps Node up now ("" nothing).
func (s *Server) parkHold(ctx context.Context) string {
	if n := s.park.inflight.Load(); n > 0 {
		return fmt.Sprintf("%d request(s) to Node open", n)
	}
	if s.Threads != nil {
		if g := s.Threads.Gen(); g != nil {
			if ids := g.BusyIDs(); len(ids) > 0 {
				return "a generation running (" + ids[0] + ")"
			}
		}
	}
	if ids := s.taskMirror.NodeRuns(); len(ids) > 0 {
		return "a task Node runs (" + ids[0] + ")"
	}
	if s.Capture.NodeOwned() {
		return "the capture host is Node's"
	}
	// A launch that left a startup step to Node serves no route before
	// Node is ready (goReady): a park there left every Go route waiting
	// 30 s for a Node nothing woke, then answering 503 "Alma server is
	// starting", until Alma was quit (Discord: watsonldac).
	if !s.early.Load() {
		hold := "startup steps left to Node"
		if s.earlyWhy != "" {
			hold += " (" + s.earlyWhy + ")"
		}
		return hold
	}
	return parkBootNeed(s, ctx)
}

// parkCheck parks Node when it went unused for parkIdleAfter and nothing
// holds it; it reports whether it did and the hold ("" none).
func (s *Server) parkCheck(ctx context.Context, now time.Time) (bool, string) {
	if !s.lazy() || s.Child.Idle() {
		s.parkHeld("")
		return false, ""
	}
	last := s.park.last.Load()
	if last == 0 {
		// Woken before any use was seen: the clock starts now.
		s.park.last.CompareAndSwap(0, now.UnixNano())
		return false, ""
	}
	idle := now.Sub(time.Unix(0, last))
	if idle < s.parkWindow() {
		return false, ""
	}
	hold := s.parkHold(ctx)
	s.parkHeld(hold)
	if hold != "" {
		return false, hold
	}
	// A use that came in while the holds were read keeps it up.
	if s.park.last.Load() != last || s.park.inflight.Load() > 0 {
		return false, ""
	}
	s.park.mu.Lock()
	why := s.park.why
	s.park.mu.Unlock()
	reason := fmt.Sprintf("unused for %s", idle.Round(time.Second))
	if why != "" {
		reason += ", last: " + why
	}
	s.parkPluginKnown(ctx) // G328
	s.parkPluginLists(ctx) // G409
	if !s.parkNode(reason) {
		return false, ""
	}
	s.park.last.Store(0)
	return true, ""
}

// parkHeld logs a hold when it changes.
func (s *Server) parkHeld(hold string) {
	s.park.mu.Lock()
	changed := hold != s.park.held
	s.park.held = hold
	s.park.mu.Unlock()
	if changed && hold != "" {
		log.Printf("[GoLazy] Node kept up: %s", hold)
	}
}

// parkerStart runs the parker until ctx ends.
func (s *Server) parkerStart(ctx context.Context) {
	if !s.lazy() {
		return
	}
	if s.nodeGetenv("ALMA_NODE_NO_PARK") == "1" {
		log.Printf("[GoLazy] parker off (ALMA_NODE_NO_PARK=1)")
		return
	}
	go func() {
		t := time.NewTicker(parkEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				s.parkCheck(ctx, now)
			}
		}
	}()
}
