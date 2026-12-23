package memories

// What the screen activity analyzer teaches (activitypush.go) is kept apart
// from what conversations left (Discord: jym): Settings → Memory lists and
// clears each on its own, a turn's context names where such a memory came
// from, and memory.activityInChats=false keeps them out of turns. The Node
// copies are in electron/memory-service.ts.

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// activitySource is metadata.activitySource of the analyzer's memories.
const activitySource = "activity_session"

// activityWhere holds for a row the analyzer wrote. The column is
// JSON.stringify's text: no spaces, and a quote inside a value is escaped.
const activityWhere = `ifnull(instr("metadata", '"activitySource":"` + activitySource + `"'), 0) > 0`

// The list's ?from= and the clear's from.
const (
	fromActivityFilter = "activity"
	fromChatFilter     = "chat"
)

// memFilter picks memories by thread and by where they came from.
type memFilter struct{ threadID, from string }

// where is the filter as a WHERE clause with a trailing space, or "".
func (f memFilter) where() (string, []any) {
	var conds []string
	var args []any
	if f.threadID != "" {
		conds = append(conds, `"thread_id" = ?`)
		args = append(args, f.threadID)
	}
	switch f.from {
	case fromActivityFilter:
		conds = append(conds, activityWhere)
	case fromChatFilter:
		conds = append(conds, `NOT (`+activityWhere+`)`)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return `WHERE ` + strings.Join(conds, ` AND `) + ` `, args
}

// fromActivity reports a memory's metadata as the analyzer's.
func fromActivity(meta any) bool {
	o, ok := jsonx.AsObject(meta)
	return ok && o != nil && o.Val("activitySource") == activitySource
}

// activityInChats is Settings → Memory → "Use screen activity memories in
// chats" (on unless turned off).
func activityInChats(db *sql.DB) bool {
	return jsonx.Truthy(memSetting(db, "activityInChats", true))
}

// activityLabel marks the analyzer's memories in a turn's context.
func activityLabel(meta any) string {
	if fromActivity(meta) {
		return " (from screen activity)"
	}
	return ""
}

func activityMemoryIDs(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query(`SELECT "id" FROM "memories" WHERE ` + activityWhere)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// clearFrom is POST /api/memories/clear {"from":"activity"|"chat"}: deletes
// what screen activity taught, or everything else. A route of its own and not
// DELETE /api/memories?from=, which a server that doesn't know from yet
// would answer by deleting every memory. Go only.
func (s *Service) clearFrom(w http.ResponseWriter, r *http.Request, body []byte, _ bool) error {
	from := ""
	if v, err := jsonx.Parse(body); err == nil {
		if o, ok := jsonx.AsObject(v); ok && o != nil {
			from, _ = o.Val("from").(string)
		}
	}
	if from != fromActivityFilter && from != fromChatFilter {
		httpx.Error(w, r, 400, `from must be "activity" or "chat"`)
		return nil
	}
	ctx := context.WithoutCancel(r.Context())
	db, err := s.writeDB(ctx)
	if err != nil {
		return err
	}
	where, args := memFilter{from: from}.where()
	var n int64
	if err := writeTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM memory_embeddings WHERE memory_id IN (SELECT "id" FROM "memories" `+where+`)`, args...); err != nil {
			return err
		}
		invalidateEmbedCache()
		res, err := tx.Exec(`DELETE FROM "memories" `+where, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	}); err != nil {
		return err
	}
	out := jsonx.NewObject()
	out.Set("deleted", float64(n))
	httpx.JSON(w, r, 200, out)
	return nil
}
