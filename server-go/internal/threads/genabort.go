package threads

// Lifecycle endgame F2 (PLAN.md "Lifecycle endgame"): Go aborts a Go
// generation by frame. A stop or supersede Go serves (genctl.go) used to ask
// Node over HTTP, /__alma_go/turn/tool-context/close, to run stopGeneration's
// context phase (abort the controller, drop the registry entry, kill the
// thread's processes, clear the hooks) and, for a stop, the row phase after
// Go's broadcasts. Now both go on the bridge socket, in order with
// everything else Go sends:
//
//	Go → Node  {"type":"__alma_go","op":"gen","action":"abort","reqId":"…","turnId":"…","gid":G,"reason":"stop"|"supersede"}
//	Node → Go  {"type":"__alma_go","op":"gen_aborted","reqId":"…","stopped":bool,"threadId":"…","inflight":"…"|null}
//	Go → Node  {"type":"__alma_go","op":"gen","action":"settle","turnId":"…"}   (a stop's row phase; no answer)
//
// Node aborts only the controller of generation G (the one Go's registry
// names for the thread): a turn whose controller is another one answers
// stopped:false, and Go hands the client's frame to Node as before. The
// abort's registry delete reaches Go as Node's numbered gen frame before the
// answer. Only a turn whose begin said `genFrames` (Node handles the frame)
// is aborted this way. Kill switch ALMA_NODE_GEN_ABORT=1 (or the endgame's
// ALMA_NODE_GEN_OWNER=1, slice B's ALMA_NODE_GEN_REGISTRY=1): the HTTP call.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strconv"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// genAbortInGo: lifecycle endgame F2 is on.
func genAbortInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_ABORT") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// genFramer is the runner's answer to whether Node takes a turn's abort as a
// frame (the begin's genFrames; turns.Runner).
type genFramer interface {
	GenFrames(turnID string) bool
}

// genAbortFrame is Go's gen frame to Node (F2).
type genAbortFrame struct {
	Type   string `json:"type"`
	Op     string `json:"op"`
	Action string `json:"action"`
	ReqID  string `json:"reqId,omitempty"`
	TurnID string `json:"turnId"`
	Gid    uint64 `json:"gid,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// genAborted is Node's answer to an abort frame.
type genAborted struct {
	ReqID    string  `json:"reqId"`
	Stopped  bool    `json:"stopped"`
	ThreadID string  `json:"threadId,omitempty"`
	Inflight *string `json:"inflight,omitempty"`
}

var errBridgeDown = errors.New("threads: the bridge to Node went down")

// abortByFrame reports whether this turn's stop goes to Node as a frame.
func (s *Service) abortByFrame(turnID string) bool {
	if !genAbortInGo() {
		return false
	}
	f, ok := s.ctl.Runner.(genFramer)
	return ok && f.GenFrames(turnID)
}

// closeTurn runs a phase of a Go-served stop or supersede in Node: by frame
// (F2) or over /turn/tool-context/close.
func (s *Service) closeTurn(ctx context.Context, threadID string, req nodebridge.TurnToolContextCloseRequest) (*nodebridge.TurnToolContextCloseResponse, error) {
	if !s.abortByFrame(req.TurnID) {
		return s.ctl.Bridge.TurnToolContextClose(ctx, req)
	}
	if req.Settle {
		// The row phase: in order after Go's stop broadcasts; nothing is read back.
		err := s.Channel.SendUpstream(ctx, jsonx.Marshal(genAbortFrame{Type: "__alma_go", Op: "gen", Action: "settle", TurnID: req.TurnID}))
		return &nodebridge.TurnToolContextCloseResponse{Settled: err == nil}, err
	}
	var gid uint64
	if e, ok := s.ctl.Gen.Get(threadID); ok {
		gid = e.Gid
	}
	id := "a" + strconv.FormatUint(s.abortID.Add(1), 10)
	ch := make(chan genAborted, 1)
	s.abortMu.Lock()
	if s.aborts == nil {
		s.aborts = map[string]chan genAborted{}
	}
	s.aborts[id] = ch
	s.abortMu.Unlock()
	defer func() {
		s.abortMu.Lock()
		delete(s.aborts, id)
		s.abortMu.Unlock()
	}()
	if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(genAbortFrame{Type: "__alma_go", Op: "gen", Action: "abort", ReqID: id, TurnID: req.TurnID, Gid: gid, Reason: req.Reason})); err != nil {
		return nil, err
	}
	select {
	case a, ok := <-ch:
		if !ok {
			return nil, errBridgeDown
		}
		if a.Stopped {
			log.Printf("[genctl] thread %s: %s of go turn %s: generation %d aborted by Go's frame", threadID, req.Reason, req.TurnID, gid)
		}
		return &nodebridge.TurnToolContextCloseResponse{Stopped: a.Stopped, ThreadID: a.ThreadID, Inflight: a.Inflight}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// onGenAborted is Node's answer to an abort frame.
func (s *Service) onGenAborted(msg []byte) {
	var a genAborted
	if err := json.Unmarshal(msg, &a); err != nil || a.ReqID == "" {
		return
	}
	s.abortMu.Lock()
	ch := s.aborts[a.ReqID]
	delete(s.aborts, a.ReqID)
	s.abortMu.Unlock()
	if ch != nil {
		ch <- a
		close(ch)
	}
}

// failAborts: the bridge went down; no answer will come.
func (s *Service) failAborts() {
	s.abortMu.Lock()
	pending := s.aborts
	s.aborts = nil
	s.abortMu.Unlock()
	for _, ch := range pending {
		close(ch)
	}
}
