package threads

// Lifecycle endgame F4 (PLAN.md "Lifecycle endgame"): a Go turn's finish
// and end state go to Node as pushes on the bridge socket, in order with
// everything else Go sends, instead of /__alma_go/turn/finish and
// /__alma_go/turn/end-state:
//
//	Go → Node  {"type":"__alma_go","op":"turn_call","reqId":"…","call":"finish"|"end-state","body":{…}}
//	Node → Go  {"type":"__alma_go","op":"turn_reply","reqId":"…","status":200,"body":{…}}
//
// The body and the answer are the HTTP call's; Node runs the same handler
// (GoTurnBridge.pushedCall). The turns runner decides per turn
// (turns/finishpush.go).

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type turnCallFrame struct {
	Type  string `json:"type"`
	Op    string `json:"op"`
	ReqID string `json:"reqId"`
	Call  string `json:"call"`
	Body  any    `json:"body"`
}

type turnReply struct {
	ReqID  string          `json:"reqId"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// PushTurnCall sends a Go turn's call (finish, end-state) to Node on the
// bridge socket and decodes Node's answer into out. A status other than
// 200 is a *nodebridge.TurnHTTPError, as over HTTP.
func (s *Service) PushTurnCall(ctx context.Context, call string, body, out any) error {
	id := "c" + strconv.FormatUint(s.abortID.Add(1), 10)
	ch := make(chan turnReply, 1)
	s.abortMu.Lock()
	if s.calls == nil {
		s.calls = map[string]chan turnReply{}
	}
	s.calls[id] = ch
	s.abortMu.Unlock()
	defer func() {
		s.abortMu.Lock()
		delete(s.calls, id)
		s.abortMu.Unlock()
	}()
	if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(turnCallFrame{Type: "__alma_go", Op: "turn_call", ReqID: id, Call: call, Body: body})); err != nil {
		return err
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return errBridgeDown
		}
		if r.Status != 200 {
			b := string(r.Body)
			if len(b) > 4096 {
				b = b[:4096]
			}
			return &nodebridge.TurnHTTPError{Path: "turn_call " + call, Status: r.Status, Body: b}
		}
		return json.Unmarshal(r.Body, out)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// onTurnReply is Node's answer to a pushed call.
func (s *Service) onTurnReply(msg []byte) {
	var r turnReply
	if err := json.Unmarshal(msg, &r); err != nil || r.ReqID == "" {
		return
	}
	s.abortMu.Lock()
	ch := s.calls[r.ReqID]
	delete(s.calls, r.ReqID)
	s.abortMu.Unlock()
	if ch != nil {
		ch <- r
		close(ch)
	}
}

// failCalls: the bridge went down; no answer will come.
func (s *Service) failCalls() {
	s.abortMu.Lock()
	pending := s.calls
	s.calls = nil
	s.abortMu.Unlock()
	for _, ch := range pending {
		close(ch)
	}
}
