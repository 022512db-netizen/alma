package herdr

// GET /api/herdr/rewind/points, /api/herdr/rewind/preview and
// /api/herdr/chat/turns (index.ts rewindInfo, rewindPreview and the chat
// rail's turns) on the Go runtime. Any read that fails is Node's to
// answer.

import (
	"context"
	"errors"
	"net/http"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// errRewindDefer leaves a rewind request to Node.
var errRewindDefer = errors.New("herdr: rewind left to Node")

// chatTurnIndexes are chatTurns' turnIndexes, one for the process as in
// rewind.ts.
var chatTurnIndexes TurnIndexes

// rewindAgent is rewindAgent: the agent kind a pane's rewind goes by
// (omp's sessions read as pi's); ok false is null.
func rewindAgent(p *jsonx.Object) (string, bool) {
	if p.Val("agent") == "omp" {
		return "omp", true
	}
	if s := objOf(p.Val("agent_session")); s != nil {
		if a, ok := s.Val("agent").(string); ok {
			return a, true
		}
	}
	a, ok := p.Val("agent").(string)
	return a, ok
}

// rewindCwd is p.foreground_cwd || p.cwd || null ("" for null).
func rewindCwd(p *jsonx.Object) string {
	for _, k := range []string{"foreground_cwd", "cwd"} {
		if v := p.Val(k); jsonx.Truthy(v) {
			return jsonx.ToString(v)
		}
	}
	return ""
}

func rewindUnsupported(reason string, conversation bool) *jsonx.Object {
	return obj("supported", false, "reason", reason, "conversation", conversation, "code", false, "points", []any{})
}

// RewindInfo is rewindInfo: what a chat can be rewound to.
func (r *Runtime) RewindInfo(ctx context.Context, pane string) (*jsonx.Object, error) {
	if r.o.Checkpoints == nil {
		return nil, errRewindDefer
	}
	p := r.PaneSession(pane)
	if p == nil {
		return rewindUnsupported("pane_not_found", false), nil
	}
	if r.Router.remoteAddress(pane) != "" {
		return rewindUnsupported("remote", false), nil
	}
	agent, hasAgent := rewindAgent(p)
	conversation := isResumable(agent) || agent == "agy"
	found := r.Transcripts.For(pane)
	if found.Code != "" {
		return rewindUnsupported(found.Code, conversation), nil
	}
	t := found.Reader(r.Images)
	if t == nil {
		return nil, errRewindDefer
	}
	points, err := RewindPoints(t)
	if err != nil {
		return nil, errRewindDefer
	}
	list := []Checkpoint{}
	if cwd := rewindCwd(p); cwd != "" {
		list = r.o.Checkpoints.List(ctx, cwd)
	}
	out := make([]any, 0, len(points))
	anyCode := false
	agy := hasAgent && agent == "agy"
	for _, pt := range points {
		after, before := CheckpointWindow(pt)
		code := CheckpointFor(list, after, before) != nil
		anyCode = anyCode || code
		modes := []any{}
		if agy {
			// agy puts back the files it changed itself, so it always
			// rewinds both; its conversation alone needs a snapshot of the
			// code to keep.
			modes = append(modes, "both")
			if len(list) > 0 {
				modes = append(modes, "conversation")
			}
		} else {
			if conversation && code {
				modes = append(modes, "both")
			}
			if conversation {
				modes = append(modes, "conversation")
			}
		}
		if code {
			modes = append(modes, "code")
		}
		o := obj("id", pt.ID, "text", pt.Text)
		if pt.Time != "" {
			o.Set("time", pt.Time)
		}
		if pt.Images != nil {
			o.Set("images", herdrtranscript.ImagesJS(pt.Images))
		}
		o.Set("code", code)
		o.Set("modes", modes)
		out = append(out, o)
	}
	res := obj("supported", conversation || anyCode, "conversation", conversation, "code", len(list) > 0)
	if hasAgent {
		res.Set("agent", agent)
	}
	res.Set("points", out)
	return res, nil
}

// rewindFound is what rewindTarget finds: the pane, its agent, its
// transcript and the message among its points.
type rewindFound struct {
	p        *jsonx.Object
	agent    string
	hasAgent bool
	t        *herdrtranscript.Transcript
	points   []RewindPoint
	index    int
	point    RewindPoint
	cwd      string
}

// rewindTarget is rewindTarget for the formats Go reads: its throws are
// RPCErrors; errRewindDefer leaves the request to Node.
func (r *Runtime) rewindTarget(pane, message string) (*rewindFound, error) {
	p := r.PaneSession(pane)
	if p == nil {
		return nil, &RPCError{Code: "pane_not_found", Message: "no such pane"}
	}
	if r.Router.remoteAddress(pane) != "" {
		return nil, &RPCError{Code: "unsupported", Message: "chats on another computer can't be rewound yet"}
	}
	found := r.Transcripts.For(pane)
	if found.Code != "" {
		return nil, &RPCError{Code: found.Code, Message: "the chat has no session to rewind"}
	}
	t := found.Reader(r.Images)
	if t == nil {
		return nil, errRewindDefer
	}
	points, err := RewindPoints(t)
	if err != nil {
		return nil, errRewindDefer
	}
	for i, pt := range points {
		if pt.ID == message {
			agent, has := rewindAgent(p)
			return &rewindFound{p: p, agent: agent, hasAgent: has, t: t, points: points, index: i, point: pt, cwd: rewindCwd(p)}, nil
		}
	}
	return nil, &RPCError{Code: "message_not_found", Message: "that message is not in the chat any more"}
}

// RewindPreview is rewindPreview: what rewinding the code to before the
// message would change (nil: nothing to rewind it to).
func (r *Runtime) RewindPreview(ctx context.Context, pane, message string) (*CheckpointChanges, error) {
	if r.o.Checkpoints == nil {
		return nil, errRewindDefer
	}
	found, err := r.rewindTarget(pane, message)
	if err != nil {
		return nil, err
	}
	cwd := found.cwd
	if cwd == "" {
		return nil, nil
	}
	after, before := CheckpointWindow(found.point)
	cp := CheckpointFor(r.o.Checkpoints.List(ctx, cwd), after, before)
	if cp == nil {
		return nil, nil
	}
	ch, err := r.o.Checkpoints.Changes(ctx, cwd, cp.Tree)
	if err != nil {
		return nil, errRewindDefer
	}
	return ch, nil
}

// rewindPointsRoute is GET /api/herdr/rewind/points?pane=.
func (s *Service) rewindPointsRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := paneQuery(r)
	if !ok {
		return httpx.ErrDefer
	}
	pane := q["pane"]
	if pane == "" {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "expected ?pane=")
		return nil
	}
	s.Runtime.Transcripts.Prepare(pane)
	out, err := s.Runtime.RewindInfo(r.Context(), pane)
	if err != nil {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// rewindPreviewRoute is GET /api/herdr/rewind/preview?pane=&message=.
func (s *Service) rewindPreviewRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := paneQuery(r)
	if !ok {
		return httpx.ErrDefer
	}
	pane, message := q["pane"], q["message"]
	if pane == "" || message == "" {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "expected ?pane=&message=")
		return nil
	}
	ch, err := s.Runtime.RewindPreview(r.Context(), pane, message)
	var re *RPCError
	switch {
	case errors.As(err, &re):
		httpx.JSON(w, r, http.StatusOK, obj("changes", nil, "error", obj("code", re.Code, "message", re.Message)))
	case err != nil:
		return httpx.ErrDefer
	case ch == nil:
		httpx.JSON(w, r, http.StatusOK, obj("changes", nil))
	default:
		httpx.JSON(w, r, http.StatusOK, obj("changes", ch.JS()))
	}
	return nil
}

// chatTurnsRoute is GET /api/herdr/chat/turns?pane=: every message the
// user sent in the pane's session, for the chat's message rail.
func (s *Service) chatTurnsRoute(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := paneQuery(r)
	if !ok {
		return httpx.ErrDefer
	}
	rt := s.Runtime
	pane := q["pane"]
	rt.Transcripts.Prepare(pane)
	found := rt.Transcripts.For(pane)
	if found.Code != "" {
		rpcError(w, r, http.StatusOK, found.Code, "no chat transcript for this pane")
		return nil
	}
	t := found.Reader(rt.Images)
	if t == nil {
		return httpx.ErrDefer
	}
	session, err := branchSession(t, found.SessionID)
	if err != nil {
		return httpx.ErrDefer
	}
	turns, err := chatTurnIndexes.ChatTurns(t)
	if err != nil {
		return httpx.ErrDefer
	}
	l := make([]any, len(turns))
	for i, c := range turns {
		l[i] = c.JS()
	}
	httpx.JSON(w, r, http.StatusOK, obj("session_id", session, "turns", l))
	return nil
}
