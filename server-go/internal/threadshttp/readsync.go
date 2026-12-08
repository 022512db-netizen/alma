package threadshttp

// POST /api/threads/:id/read: a chat read on one device is read on all
// (Discord: Been, "已读的 Replies 电脑和移动端没有同步"). Each device kept
// its own unread marks — the desktop's dot, the phone's New Replies — so a
// reply read on the phone still waited as unread on the computer. The read
// goes into metadata.readAt (epoch ms, only ever moving forward), written
// with skipUpdatedAt so reading never moves the thread in the list, and
// thread_read {threadId, at} tells the other devices. A device that was
// away compares readAt with what it holds when it next loads the list.
//
// Body {at?: ms}; left out, now. Answers {readAt}.

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func registerReadSync(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/threads/:id/read", Group, true, s.markRead)
}

func (s *Service) markRead(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	threadID := router.Param(r, "id")
	at := float64(time.Now().UnixMilli())
	if len(body) > 0 {
		in, ok := jsonBody(r, body, over)
		if !ok {
			httpx.JSON(w, r, http.StatusBadRequest, patObj("error", "invalid body"))
			return nil
		}
		if n, ok := in.Val("at").(float64); ok && n > 0 && !math.IsInf(n, 0) {
			at = math.Floor(n)
		}
	}
	ctx := r.Context()
	readAt := at
	found, written := false, false
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		existing, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || existing == nil {
			return err
		}
		found = true
		switch m := existing.Val("metadata").(type) {
		case nil:
		case *jsonx.Object:
			if n, ok := m.Val("readAt").(float64); ok && n >= at {
				readAt = n
				return nil
			}
		default:
			return errDefer // metadata that isn't an object stays as it is
		}
		patch := jsonx.NewObject()
		patch.Set("readAt", readAt)
		upd := jsonx.NewObject()
		upd.Set("metadata", patch)
		written = true
		_, err = updateRow(tx, threadID, upd, true)
		return err
	})
	if err != nil {
		httpx.JSON(w, r, http.StatusConflict, patObj("error", "read not saved"))
		return nil
	}
	if !found {
		httpx.JSON(w, r, http.StatusNotFound, patObj("error", "Thread not found"))
		return nil
	}
	if written {
		s.broadcastRead(ctx, threadID, readAt)
	}
	httpx.JSON(w, r, http.StatusOK, patObj("readAt", readAt))
	return nil
}

func (s *Service) broadcastRead(ctx context.Context, threadID string, at float64) {
	ev := jsonx.NewObject()
	ev.Set("threadId", threadID)
	ev.Set("at", at)
	s.broadcast(ctx, "thread_read", ev)
}
