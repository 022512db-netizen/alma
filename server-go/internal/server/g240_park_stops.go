package server

// G240: a parked child does not stop Go's schedulers. Node's server.stop()
// (its SIGTERM, or stdin closing: how a park ends it) posts {op:"stop"} to
// Go's cron and, when it held the heartbeat, to Go's heartbeat timer, as
// it does when the app quits. A park is not a quit: the stop of a child
// being parked (the supervisor idle again) is answered and not obeyed, so
// cron and the heartbeat run on in Go as on an idle launch, and the next
// child's op start adopts them. The heartbeat a Node held is Go's again
// (G211's owner Node → none → hbTake, parkIdle), so its ticks run in Go and
// a later Node is told ALMA_GO_HEARTBEAT=1. A quit (the supervisor still
// demanded) stops them as before.
//
// Kill switch ALMA_NODE_PARK_REARM=1 (G237).

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/yetone/alma/server-go/internal/cron"
	"github.com/yetone/alma/server-go/internal/heartbeat"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// parkedStop answers a parked child's stop to cron or the heartbeat; false
// leaves the request (body intact) to its handler.
func (s *Server) parkedStop(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || (r.URL.Path != cron.NodeBridgePath && r.URL.Path != heartbeat.NodeBridgePath) {
		return false
	}
	if os.Getenv("ALMA_NODE_PARK_REARM") == "1" || !s.lazy() || s.Child == nil || !s.Child.Idle() || !s.fromNode(r) {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, httpx.BodyLimit))
	r.Body = io.NopCloser(bytes.NewReader(data))
	if err != nil {
		return false
	}
	v, err := jsonx.Parse(data)
	if err != nil {
		return false
	}
	if o, ok := jsonx.AsObject(v); !ok || o.Val("op") != "stop" {
		return false
	}
	log.Printf("[GoLazy] %s: the parked child's stop is not obeyed (Go runs it on)", r.URL.Path)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
	return true
}

// parkHeartbeat: the heartbeat a Node held is Go's again.
func (s *Server) parkHeartbeat() {
	if s.Heartbeat == nil || s.hbOwned() || !s.hbOwnable() {
		return
	}
	if s.hbOwner.CompareAndSwap(loopOwnerNode, loopOwnerNone) && s.hbTake() {
		log.Printf("[GoLazy] heartbeat back in Go (Node parked)")
	}
}
