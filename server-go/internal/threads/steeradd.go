package threads

// G4b (PLAN.md "G4b: steering"), the add half: a steer for a live Go turn
// (genctl serveSteer) is served in Go instead of by POST
// /__alma_go/turn/steering (goTurnSteerAdd → steerGoTurn):
//
//   - the checks goTurnSteerAdd made: the personal agent's main conversation
//     forks (Go's since G249, busyfork.go), a plain generate_response does not fold into a
//     background-resume turn (Node's), a turn that is no longer live is
//     a new send (Node's);
//   - the steering row: written, indexed and broadcast by Go (SteerSave,
//     threadshttp.SaveSteerUser);
//   - Node then receives, on the bridge socket after that message_added,
//
//     {"type":"__alma_go","op":"steer_queued","threadId":"…","rowId":"…",
//      "userMessage":{id,role,parts},"broadcast":bool,"timeClues":bool}
//
//     and queues the message in pendingSteeringMessages (whose mirror gives
//     Go's registry its body, B28/B30) — or, should the turn have ended
//     while the row was written, starts the follow-up turn, as
//     steerGoTurn did. Go fences after it, so the queue is in place before
//     the client's next frame. With timeClues, Go then reads the row's time
//     clues (S4b) and Node adopts the reading.
//
// Kill switch: ALMA_NODE_GEN_STEERING=1 (also ALMA_NODE_GEN_OWNER /
// ALMA_NODE_GEN_REGISTRY), as the fold's (turns.SteeringInGoEnabled).

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// SteerSaveFunc writes a steer's row (threadshttp.SaveSteerUser).
type SteerSaveFunc func(ctx context.Context, threadID string, userMessage, metadata json.RawMessage,
	push func(ctx context.Context, typ string, data any) error, committed func(threadID, rowID, message string),
) (out, msg *jsonx.Object, participation bool, why string)

// steerTurnReader is the runner's view of the turn a steer is for.
type steerTurnReader interface {
	SteerTurn(turnID string) (live, bgResume bool)
}

func steeringInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_STEERING") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// serveSteerInGo serves the steer, or answers why Node must (nothing was
// written then). "not-live" and "personal-main"/"bg-resume" hand the frame
// to Node's own handler, as the bridge's queued:false did.
func (s *Service) serveSteerInGo(f *clientFrame, turnID string) (served bool, why string) {
	if !steeringInGo() {
		return false, "kill switch"
	}
	tr, ok := s.ctl.Runner.(steerTurnReader)
	if !ok || s.SteerSave == nil || s.ctl.PersonalMain == nil {
		return false, "off"
	}
	threadID := f.Data.ThreadID
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	main, known := s.ctl.PersonalMain(ctx)
	switch {
	case !known:
		return false, "personal agent"
	case main == threadID && !s.busyForkInGo():
		return false, "personal-main"
	}
	live, bg := tr.SteerTurn(turnID)
	if main == threadID && live && !truthy(f.Data.Source) && (!s.nodeLessTurn(turnID) || localSteerInGo()) {
		// G249: the main conversation never makes the user wait; a send
		// the fork does not take is a steer, as forkBusyMainTurn's false.
		switch forked, why := s.busyFork(ctx, f, turnID); {
		case forked:
			return true, ""
		case why != "":
			return false, "personal-main"
		}
	}
	switch {
	case f.Type != "steer_generation" && bg:
		return false, "bg-resume"
	case !live:
		return false, "not-live"
	}
	// G7 (d): a Node-less turn's queue is Go's alone (localsteer.go).
	local := s.nodeLessTurn(turnID)
	if local && !localSteerInGo() {
		return false, "local steer off"
	}
	out, msg, participation, why := s.SteerSave(ctx, threadID, f.Data.UserMessage, f.Data.UserMessageMetadata,
		func(ctx context.Context, typ string, data any) error {
			return s.Broadcast(ctx, typ, json.RawMessage(jsonx.Marshal(data)), nil)
		}, ctHoldUserText)
	if why != "" {
		return false, why
	}
	rowID, _ := out.Val("id").(string)
	readClues := s.ReadTimeClues != nil && participation
	if local {
		s.queueLocalSteer(threadID, turnID, rowID, msg, out.Val("broadcast") == true, readClues)
		return true, ""
	}
	s.queueNodeSteer(ctx, threadID, rowID, msg, out.Val("broadcast") == true, readClues)
	return true, ""
}

// queueNodeSteer hands a steering row Go wrote to Node's queue
// (steer_queued, goSteerQueued).
func (s *Service) queueNodeSteer(ctx context.Context, threadID, rowID string, msg *jsonx.Object, broadcast, readClues bool) {
	frame := jsonx.NewObject()
	frame.Set("type", "__alma_go")
	frame.Set("op", "steer_queued")
	frame.Set("threadId", threadID)
	frame.Set("rowId", rowID)
	frame.Set("userMessage", msg)
	frame.Set("broadcast", broadcast)
	frame.Set("timeClues", readClues)
	if err := s.Channel.SendUpstream(ctx, jsonx.Marshal(frame)); err != nil {
		// The row is written: Node never learns of the queue entry. The
		// turn ends without it, as a steer Node lost; logged, not retried
		// (a second write would duplicate the row).
		log.Printf("[genctl] thread %s: steer_queued of %s: %v", threadID, rowID, err)
		return
	}
	if err := s.Fence(ctx); err != nil {
		log.Printf("[genctl] thread %s: fence after steer_queued: %v", threadID, err)
	} else if s.ctl.Gen != nil {
		// Node's mirror set (in before the fence's answer) carries no body
		// above the cap; this one is Go's own, byte for byte Node's queue entry.
		id, _ := msg.Val("id").(string)
		s.ctl.Gen.SteerAdoptBody(threadID, id, json.RawMessage(jsonx.Marshal(msg)))
	}
	if readClues {
		go s.readTimeClues(rowID)
	}
}
