package server

// G209: scheduled sends stay in Go after Node wakes. G49 ran Go's
// scheduled-send timer only while Node was idle and gave the sends back to
// Node's restoreScheduledSends the moment Node was asked for. Now a launch
// whose sends Go took keeps them for the whole run, as G208 keeps loops:
//
//   - the first to decide owns them: Go's idle launch (scheduledSendIdle,
//     schedTake) or Node's first start (nodeMoreEnv, schedGoNodeEnv). A
//     launch that starts Node at once leaves them Node's, as before;
//   - Node started after Go took them is told ALMA_GO_SCHEDSENDS=1: its
//     restoreScheduledSends reads nothing and armScheduledSendTimer arms
//     nothing;
//   - Go's timer no longer ends when Node is asked for. With Node up a due
//     send goes to Node's handler (threads.StartTurn's upstream send), busy
//     is the registry that mirrors Node's generations, thread_updated goes
//     through Node's broadcastThreadSync (ThreadSync);
//   - a send nobody took (Node still starting) is put back, Node is asked
//     for, and the send is looked at again 3 s later. A tick that cannot
//     read or clear tries again; a row whose metadata does not parse is
//     skipped (Node's list reads it as no metadata);
//   - the routes are Go's whether Node is idle or not; one Go gives to Node
//     (ErrDefer) is proxied here and pokes Go's timer once Node answered,
//     so the timer sees Node's write.
//
// Kill switch ALMA_NODE_SCHEDSENDS_WOKEN=1: G49 as it was (Node takes the
// sends when it wakes). Ownership needs Go's routes
// (no ALMA_NODE_GEN_LAZY_SCHEDULEDSEND=1).

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/proxy"
	"github.com/yetone/alma/server-go/internal/router"
)

const (
	schedGoKey     = "ALMA_GO_SCHEDSENDS"         // told to Node: no timer
	schedWokenKill = "ALMA_NODE_SCHEDSENDS_WOKEN" // G49: Node takes them on waking
	schedIdleCheck = 60 * time.Second             // an owned timer's look with nothing due
)

// schedOwnable: this launch can keep its sends in Go after Node wakes.
func (s *Server) schedOwnable() bool {
	return os.Getenv(schedWokenKill) != "1" && lazyIdleOn("SCHEDULEDSEND")
}

// schedTake decides for Go at an idle launch; false = Node's, or G49's
// idle-only timer.
func (s *Server) schedTake() bool {
	return s.schedOwnable() && s.schedOwner.CompareAndSwap(loopOwnerNone, loopOwnerGo)
}

// schedOwned: Go's timer holds the scheduled sends (G209).
func (s *Server) schedOwned() bool { return s.schedOwner.Load() == loopOwnerGo }

// schedGoNodeEnv is nodeMoreEnv's part: an undecided launch gives the
// sends to the Node starting now; Go's are told to Node.
func (s *Server) schedGoNodeEnv() []string {
	s.schedOwner.CompareAndSwap(loopOwnerNone, loopOwnerNode)
	if !s.schedOwned() {
		return nil
	}
	return []string{schedGoKey + "=1"}
}

// schedDeferPoke wraps a write route: one Go gives to Node while Go holds
// the sends is proxied here, then Go's timer is poked to see Node's write.
func (s *Server) schedDeferPoke(h router.Handler) router.Handler {
	return func(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
		err := h(w, r, body, over)
		if !errors.Is(err, httpx.ErrDefer) || !s.schedOwned() || s.Proxy == nil {
			return err
		}
		proxy.Trace("defer", r)
		if why := httpx.DeferWhy(err); why != "" { // G349
			r = r.WithContext(httpx.WithDeferWhy(r.Context(), why))
		}
		s.Proxy.ServeHTTP(w, r)
		s.schedPoke()
		return nil
	}
}
