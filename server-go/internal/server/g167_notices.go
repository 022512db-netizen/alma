package server

// G167: the personal agent's notices (postNotice) and the stamps it puts on
// its rows (updateNoticeMeta, setReplyTo, hideRepeat) are written here
// (threadshttp's g167notice.go), so a routed notification no longer wakes
// Node to post it. Anything Go is not sure of still goes to Node.
// ALMA_NODE_PERSONAL_NOTICES=1 leaves them all to Node.
//
// G168: repeatOf too, the check of whether a reply restates the one before
// it (cronops.RepeatedReply over the thread's active path).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/cronops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

const personalNoticesNodeKey = "ALMA_NODE_PERSONAL_NOTICES"

func (s *Server) personalNoticesGo(h *personal.NodeHost, ths *threadshttp.Service) {
	if ths == nil || ths.Reindex == nil || s.Threads == nil || os.Getenv(personalNoticesNodeKey) == "1" {
		return
	}
	push := func(ctx context.Context, typ string, data any) error {
		return s.Threads.Broadcast(ctx, typ, json.RawMessage(jsonx.Marshal(data)), nil)
	}
	done := func(op string, err error) bool {
		if err == nil {
			return true
		}
		if !errors.Is(err, threadshttp.ErrCronPostDefer) {
			log.Printf("[personal-go] %s: %v, Node writes it", op, err)
		}
		return false
	}
	h.GoPostNotice = func(ctx context.Context, threadID, text, noticeID string, meta *jsonx.Object, replyTo any) (string, bool) {
		id, err := ths.NoticePost(ctx, threadID, text, noticeID, meta, replyTo, push)
		return id, done("postNotice", err)
	}
	h.GoNoticeMeta = func(ctx context.Context, messageID string, meta *jsonx.Object) bool {
		return done("updateNoticeMeta", ths.NoticeMeta(ctx, messageID, meta))
	}
	h.GoSetReplyTo = func(ctx context.Context, messageID string, replyTo any) bool {
		return done("setReplyTo", ths.NoticeReplyTo(ctx, messageID, replyTo))
	}
	h.GoHideRepeat = func(ctx context.Context, messageID, ofID string) bool {
		return done("hideRepeat", ths.NoticeHideRepeat(ctx, messageID, ofID))
	}
	h.GoRepeatOf = func(ctx context.Context, threadID, messageID string) (string, bool) {
		db := s.DB()
		if db == nil {
			return "", false
		}
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return "", false
		}
		defer tx.Rollback()
		th, err := threadshttp.ReadThreadLive(tx, threadID)
		if err != nil {
			return "", false
		}
		var path []any
		if th != nil {
			path, _ = th.Val("messages").([]any)
		}
		return cronops.RepeatedReply(path, messageID)
	}
}
