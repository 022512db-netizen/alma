package threadshttp

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

// ACPContinueRow is goTurnAcpContinue's addMessage and broadcast for a
// Node-less ACP turn (G279): the 'continue' user message a permission
// denial's auto-continuation sends, {id: user-acp-continue-<ms>, role:
// user, parts: [{type: text, text: continue}]}, parent the activePath's
// last id and depth its length (read in the transaction), appended to the
// path; then the index, message_added (Node's notice-added when Go cannot)
// and its time clues. false: nothing was written.
func (s *Service) ACPContinueRow(ctx context.Context, threadID string, push func(ctx context.Context, typ string, data any) error) bool {
	db, err := s.db()
	if err != nil {
		log.Printf("[ACP] continuation message: %v", err)
		return false
	}
	uiID := "user-acp-continue-" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	id := threadID + "--" + uiID
	part := jsonx.NewObject()
	part.Set("type", "text")
	part.Set("text", "continue")
	msg := jsonx.NewObject()
	msg.Set("id", uiID)
	msg.Set("role", "user")
	msg.Set("parts", []any{part})
	if err := msgtree.Insert(ctx, db, msgtree.Request{
		ThreadID:           threadID,
		Row:                msgtree.Row{ID: id, Message: jsonx.MarshalString(msg), Metadata: "{}", SlotID: id},
		AppendToActivePath: true,
		ParentFromPath:     true,
		UserParticipation:  true,
		Role:               "user",
	}); err != nil {
		log.Printf("[ACP] continuation message: %v", err)
		return false
	}
	if push == nil || s.Reindex == nil || !s.cronPostIndexed(ctx, db, threadID, id, push) {
		if _, err := s.threadsRT(ctx, "notice-added", "threadId", threadID, "messageId", id); err != nil {
			log.Printf("[ACP] thread %s: Node's index and broadcast of %s did not answer: %v", threadID, id, err)
		}
	}
	s.timeClues(ctx, id, "ACP")
	return true
}
