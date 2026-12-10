package threads

// G249: a send to the personal agent's main conversation while a Go turn
// runs there is forked in Go (the server's BusyFork, g249_personalbusy.go),
// as Node's WS handler forkBusyMainTurn forked it once goTurnSteerAdd
// handed the frame back ("personal-main"): the user's row goes in at once,
// marked personalBusy, and a side reply or a background run answers it
// outside the turn in progress. A send the fork does not take (a source,
// an attachment, no text) is a steer, as there. Should nothing take it
// after all, requeue hands the row to the turn's queue (or a follow-up
// turn), as answerBusyMainTurn's fallback did.
//
// Kill switch: ALMA_NODE_PERSONAL_BUSY=1 (Node forks, as before).

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// BusyForkFunc forks the send. forked: the row is written and the answer
// under way. !forked with why == "": not the fork's (the steer goes on);
// why != "": nothing was written, Node's handler forks it.
type BusyForkFunc func(ctx context.Context, threadID string, userMessage, metadata json.RawMessage,
	push func(ctx context.Context, typ string, data any) error, committed func(threadID, rowID, message string),
	requeue func(rowID string, msg *jsonx.Object)) (forked bool, why string)

func (s *Service) busyForkInGo() bool {
	return s.BusyFork != nil && os.Getenv("ALMA_NODE_PERSONAL_BUSY") != "1"
}

func (s *Service) busyFork(ctx context.Context, f *clientFrame, turnID string) (bool, string) {
	threadID := f.Data.ThreadID
	push := func(ctx context.Context, typ string, data any) error {
		return s.Broadcast(ctx, typ, json.RawMessage(jsonx.Marshal(data)), nil)
	}
	local := s.nodeLessTurn(turnID)
	requeue := func(rowID string, msg *jsonx.Object) { s.busyRequeue(threadID, turnID, local, rowID, msg) }
	return s.BusyFork(ctx, threadID, f.Data.UserMessage, f.Data.UserMessageMetadata, push, ctHoldUserText, requeue)
}

// busyRequeue is answerBusyMainTurn's fallback for the row Go forked: the
// generation running now takes it as a steer, or a follow-up turn of its
// own if none runs (goSteerQueued; queueLocalSteer for a Node-less turn).
// Its queue entry is {id: saved.id, role, parts}, as Node's. local: the
// forked turn was Node-less (an ended turn is no longer known as one).
func (s *Service) busyRequeue(threadID, turnID string, local bool, rowID string, msg *jsonx.Object) {
	entry := jsonx.NewObject()
	entry.Set("id", rowID)
	entry.Set("role", msg.Val("role"))
	entry.Set("parts", msg.Val("parts"))
	if cur, ok := s.ctl.Gen.GoTurn(threadID); ok {
		turnID, local = cur, s.nodeLessTurn(cur)
	}
	if local {
		s.queueLocalSteer(threadID, turnID, rowID, entry, true, false)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	log.Printf("[Personal] thread %s: busy message %s handed back to the main conversation", threadID, rowID)
	s.queueNodeSteer(ctx, threadID, rowID, entry, true, false)
}
