package server

// G178: the personal agent's tool hooks on Go's turns. With the agent Go's,
// a turn's prepare carries personalGate and the runner acks and gates each
// call here (turns/personalgate.go), so the agent's main thread and its
// background runs no longer keep their tools in Node.

import (
	"context"
	"encoding/json"
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
)

// personalGoGates reports whether the personal agent is Go's.
func (s *Server) personalGoGates() bool {
	return s.Personal != nil && s.Registry != nil && s.Registry.Enabled(personal.Group)
}

// personalToolGate is Runner.PersonalGate: noteToolCall (as Node's, not
// awaited) then gate. ok=false before the agent started: Node's hooks wait
// for its start.
func (s *Server) personalToolGate(ctx context.Context, toolName string, input json.RawMessage, threadID, source, userMessageID string) (string, bool) {
	if !s.personalGoGates() {
		return "", false
	}
	a := s.Personal.Current()
	if a == nil {
		return "", false
	}
	v, err := jsonx.Parse(input)
	if err != nil {
		return "", false
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Personal] ack failed: %v", r)
			}
		}()
		a.NoteToolCall(context.WithoutCancel(ctx), threadID, source, userMessageID)
	}()
	return a.Gate(ctx, toolName, v, threadID, source), true
}

// personalToolHeld is Runner.PersonalHeld.
func (s *Server) personalToolHeld(ctx context.Context, threadID, source string) bool {
	return s.personalGoGates() && s.Personal.DirectBlocked(ctx, threadID, source)
}
