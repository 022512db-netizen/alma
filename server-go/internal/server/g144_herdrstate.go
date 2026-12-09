package server

// G144: herdr's state for Node's readers that answer at once. With herdr
// on Go, Node runs no herdr service, so herdrAvailable() (the herdr and
// board skills' offer gates) said no and herdrWorkingAgents() (the
// self-updater waits for agents at work) none. Node asks here every few
// seconds (electron/herdr/index.ts setGoHerdrState) and reads its copy.

import (
	"io"
	"net/http"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// herdrStatePath is where Node asks (behind the bridge secret).
const herdrStatePath = "/__alma_go/herdr-state"

// serveHerdrState answers {available, working}.
func (s *Server) serveHerdrState(w http.ResponseWriter, r *http.Request) {
	out := jsonx.NewObject()
	available, _ := s.herdrGoAvailable(r.Context())
	out.Set("available", available)
	out.Set("working", float64(s.herdrGoWorking()))
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, out.String())
}

// herdrGoWorking is herdrWorkingAgents(): the panes of the current
// snapshot whose agent_status is "working" (0 without herdr on Go).
func (s *Server) herdrGoWorking() int {
	rt := s.herdrRT
	if rt == nil || rt.Hub == nil {
		return 0
	}
	snap := rt.Hub.CurrentSnapshot()
	if snap == nil {
		return 0
	}
	panes, _ := snap.Val("panes").([]any)
	n := 0
	for _, p := range panes {
		if o, ok := jsonx.AsObject(p); ok && o.Val("agent_status") == "working" {
			n++
		}
	}
	return n
}
