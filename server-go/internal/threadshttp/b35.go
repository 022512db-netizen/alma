package threadshttp

// B35: POST /api/channels/telegram/clear-inactive in Go (server.ts
// clearInactiveTelegramSessions). With ALMA_GO_TURNS=1 (Busy and BeginWrite
// set) Go runs Node's candidate SQL unchanged, drops the threads busy in Go
// (Node's threadBusy is Go's registry there) and the ones getThreadById does
// not find, and answers a dry run itself. A real run deletes each candidate
// through B31's deleteOne — the same transaction, gate and Node cleanup
// (threads-rt `deleted`) batch delete uses, or Node's deleteThreadCore when
// is_generating is 1 — then the thread's channel_mappings rows, as Node does
// (the foreign key's cascade has already removed them; the DELETE is kept
// for a database whose connection had foreign keys off).
//
// Deferred to Node: without TURNS; a query or body Go does not read the same
// way (a repeated key, ';', a body that is not a JSON object); a candidate
// whose thread row Drizzle could not map (a JSON column JSON.parse throws
// on: Node's 500 before anything was deleted); a thread_id that is not text;
// a database error before the first write.

import (
	"net/http"

	"github.com/yetone/alma/server-go/internal/channels"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

const clearInactiveSQL = `SELECT DISTINCT cm.thread_id AS threadId FROM channel_mappings cm
                     WHERE cm.platform = 'telegram'
                       AND cm.thread_id NOT IN (
                           SELECT thread_id FROM channel_mappings WHERE platform = 'telegram' AND is_active = 1
                       )
                       AND cm.thread_id NOT IN (SELECT thread_id FROM channel_mappings WHERE attached = 1)`

func registerB35(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/channels/telegram/clear-inactive", channels.Group, true, s.clearInactive)
}

// clearInactiveDry is the dry run's body, keys in Node's order.
type clearInactiveDry struct {
	Count     int      `json:"count"`
	ThreadIDs []string `json:"threadIds"`
}

// clearInactiveOK is the real run's body, keys in Node's order.
type clearInactiveOK struct {
	DeletedCount int      `json:"deletedCount"`
	Deleted      []string `json:"deleted"`
}

func (s *Service) clearInactive(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if s.Busy == nil || s.BeginWrite == nil {
		return httpx.ErrDefer
	}
	q, ok := query(r)
	if !ok {
		return httpx.ErrDefer
	}
	dryRun := false
	if v, ok := q["dryRun"]; ok && v == "1" {
		dryRun = true
	}
	// req.body?.dryRun === true. No body at all leaves req.body undefined.
	if len(body) > 0 || over || r.Header.Get("Content-Encoding") != "" {
		in, ok := jsonBody(r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		if in.Val("dryRun") == true {
			dryRun = true
		}
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := db.QueryContext(ctx, clearInactiveSQL)
	if err != nil {
		return httpx.ErrDefer
	}
	var ids []string
	for rows.Next() {
		var v any
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return httpx.ErrDefer
		}
		id, ok := v.(string)
		if !ok {
			rows.Close()
			return httpx.ErrDefer
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return httpx.ErrDefer
	}
	candidates := []string{}
	for _, id := range ids {
		if s.Busy(id) {
			continue
		}
		t, err := threadsTable.One(db, `WHERE "id" = ?`, id)
		if err != nil {
			return httpx.ErrDefer
		}
		if t != nil {
			candidates = append(candidates, id)
		}
	}
	if dryRun {
		httpx.JSON(w, r, http.StatusOK, clearInactiveDry{Count: len(candidates), ThreadIDs: candidates})
		return nil
	}
	out := clearInactiveOK{Deleted: []string{}}
	for _, id := range candidates {
		// A sweep of inactive Telegram sessions, not Recently Deleted
		// (Node's deleteThreadCore(id, { permanent: true })).
		if s.deleteOne(ctx, db, id, true) {
			if _, err := db.ExecContext(ctx, `DELETE FROM channel_mappings WHERE thread_id = ?`, id); err != nil {
				// Node's throw: the catch's 500, after the deletes so far.
				httpx.Error(w, r, http.StatusInternalServerError, "Failed to clear inactive Telegram sessions: "+err.Error())
				return nil
			}
			out.Deleted = append(out.Deleted, id)
		}
	}
	out.DeletedCount = len(out.Deleted)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}
