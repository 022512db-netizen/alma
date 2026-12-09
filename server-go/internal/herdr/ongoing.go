package herdr

// The chats' goals and loops on the Go runtime (index.ts ongoingDetails,
// goesOn, GET /api/herdr/ongoing): keep-going.ts's scan of each Claude Code
// or Codex chat's transcript, by pane.

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// sessionAgent is p.agent_session?.agent ?? p.agent (else empty), where only a
// string can name claude or codex.
func sessionAgent(p *jsonx.Object) string {
	v := ccGet(p.Val("agent_session"), "agent")
	if v == nil {
		v = p.Val("agent")
	}
	s, _ := v.(string)
	return s
}

// ongoingTranscript is the pane's transcript when its agent is Claude Code
// or Codex and the transcript is that agent's own.
func (r *Runtime) ongoingTranscript(paneID, agent string) (PaneTranscript, bool) {
	if agent != herdrtranscript.Claude && agent != herdrtranscript.Codex {
		return PaneTranscript{}, false
	}
	r.Transcripts.Prepare(paneID)
	found := r.Transcripts.For(paneID)
	if found.Code != "" || found.Format != agent {
		return PaneTranscript{}, false
	}
	return found, true
}

// OngoingDetails is ongoingDetails: the goal and loop of each chat on this
// machine (only one pane's, given one), by pane, for their Goal chips.
func (r *Runtime) OngoingDetails(only string) *jsonx.Object {
	out := jsonx.NewObject()
	for _, v := range asAnyList(ccGet(r.snapshot(), "panes")) {
		p := objOf(v)
		if p == nil {
			continue
		}
		id, _ := p.Val("pane_id").(string)
		if only != "" && id != only || r.Router.remoteAddress(id) != "" {
			continue
		}
		agent := sessionAgent(p)
		found, ok := r.ongoingTranscript(id, agent)
		if !ok {
			continue
		}
		if d := r.Ongoing.Detail(agent, found.Path, found.SessionID, r.o.Now()); d != nil {
			out.Set(id, d.JS())
		}
	}
	return out
}

// GoesOn is goesOn: whether the pane's agent has a loop still scheduled or
// a goal not yet reached. A long transcript is read whole first.
func (r *Runtime) GoesOn(paneID string) bool {
	p := r.PaneSession(paneID)
	if p == nil {
		return false
	}
	agent := sessionAgent(p)
	found, ok := r.ongoingTranscript(paneID, agent)
	if !ok {
		return false
	}
	return r.Ongoing.OfWhole(agent, found.Path, found.SessionID) != ""
}

func (s *Service) registerOngoingRoutes(reg *router.Registry) {
	reg.Handle(http.MethodGet, "/api/herdr/ongoing", Group, false, s.ongoingRoute)
}

// ongoingRoute is GET /api/herdr/ongoing[?pane=]: each chat's goal and
// loop, as its agent keeps them, by pane id: the chip in its header and
// the mark on its row.
func (s *Service) ongoingRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	pane := ""
	if vals := r.URL.Query()["pane"]; len(vals) == 1 {
		pane = vals[0]
	}
	rt := s.Runtime
	httpx.JSON(w, r, http.StatusOK, obj("ongoing", rt.OngoingDetails(pane), "now", rt.o.Now()))
	return nil
}
