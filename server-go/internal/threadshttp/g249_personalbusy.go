package threadshttp

// G249: the rows of the personal main conversation's busy fork
// (electron/server.ts forkBusyMainTurn / answerBusyMainTurn), written by Go:
// the user's message (SavePersonalBusyUser, steer_user.go) and the side
// replies said under it (PersonalSay), each appended at the active path's
// end as appendToMainPath's appendAtPathEndViaGo did, indexed and broadcast
// (message_added).

import (
	"context"
	"log"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

// PersonalBusyIndexed is the index and message_added of the busy fork's
// user row when SaveTurnUser left them to Node ({broadcast: false}): Node's
// notice-added does them, as its steer_queued would.
func (s *Service) PersonalBusyIndexed(ctx context.Context, threadID, id string) {
	if _, err := s.threadsRT(ctx, "notice-added", "threadId", threadID, "messageId", id); err != nil {
		log.Printf("[Personal] thread %s: Node's index and broadcast of %s did not answer: %v", threadID, id, err)
	}
}

// PersonalSay is answerBusyMainTurn's say(reply, runId): an assistant row
// {personal: {type: 'message', runId?}, replyTo?} at the end of the main
// path. The id is "" (nothing written) when the thread is gone or Go cannot
// write the row.
func (s *Service) PersonalSay(ctx context.Context, threadID, text, runID string, replyTo any,
	push func(ctx context.Context, typ string, data any) error) (string, error) {
	if s.Reindex == nil || push == nil {
		return "", ErrCronPostDefer
	}
	db, err := s.db()
	if err != nil {
		return "", ErrCronPostDefer
	}
	personal := jsonx.NewObject()
	personal.Set("type", "message")
	if runID != "" {
		personal.Set("runId", runID)
	}
	metadata := jsonx.NewObject()
	metadata.Set("personal", personal)
	if replyTo != nil {
		// replyTarget's quote, as Node spreads it (not normalized).
		metadata.Set("replyTo", replyTo)
	}
	uiID := dbrow.NewID()
	id := threadID + "--" + uiID
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", text)
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "assistant")
	msg.Set("parts", []any{part})
	if err := msgtree.Insert(ctx, db, msgtree.Request{
		ThreadID: threadID,
		Row: msgtree.Row{
			ID:       id,
			Message:  jsonx.MarshalString(msg),
			Metadata: jsonx.MarshalString(metadata),
			SlotID:   id,
		},
		AppendToActivePath: true,
		ParentFromPath:     true, // depth: the path's length
		Role:               "assistant",
	}); err != nil {
		log.Printf("[Personal] thread %s: side reply not written in Go (%v)", threadID, err)
		return "", err
	}
	log.Printf("[Personal] thread %s: row %s appended to the main path by Go", threadID, id)
	if !s.cronPostIndexed(ctx, db, threadID, id, push) {
		s.PersonalBusyIndexed(ctx, threadID, id)
	}
	return id, nil
}

// ReplyNote is replyContextText(normalizeReplyTo(v)): "" for no quote; an
// excerpt Go cannot clean as JavaScript does is an error (the send is Node's).
func ReplyNote(v any) (string, error) { return replyNote(v) }

// ReplyOrCitesNote is replyOrCitesContextText(meta).
func ReplyOrCitesNote(meta *jsonx.Object) (string, error) { return replyOrCitesNote(meta) }
