package threadshttp

import (
	"database/sql"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// GET /api/threads/:id/turns: every user message on the thread's active
// path, oldest first, as { turns: [{ id, text }] } with the text of its text
// parts (a blank line between them) clipped to turnText characters. A
// client holding only a thread's latest page (?tail=) numbers its turns
// from this. Mirrors electron/threadTurns.ts.

const turnText = 400

const threadTurnsSQL = `SELECT m.id AS id,
    (SELECT group_concat(json_extract(p.value, '$.text'), char(10) || char(10))
       FROM json_each(m.message, '$.parts') p
      WHERE json_extract(p.value, '$.type') = 'text') AS text
  FROM chat_messages m
 WHERE m.thread_id = ? AND json_valid(m.message) AND json_extract(m.message, '$.role') = 'user'`

func registerTurns(r *router.Registry, s *Service) {
	r.Handle(http.MethodGet, "/api/threads/:id/turns", GroupB22, false, s.turns)
}

func clipTurnText(s string) string {
	n := 0
	for i := range s {
		if n == turnText {
			return s[:i]
		}
		n++
	}
	return s
}

// readTurns is the thread's turns; nil, nil: no such thread.
func readTurns(tx dbtx, id string) ([]any, error) {
	t, err := threadsTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || t == nil {
		return nil, err
	}
	if ok, err := rawMetadataOK(tx, id); err != nil || !ok {
		return nil, deferWhy("metadata unreadable") // Node's JSON.parse throws
	}
	turns := []any{}
	meta, _ := jsonx.AsObject(t.Val("metadata"))
	var path []any
	if meta != nil {
		path, _ = meta.Val("activePath").([]any)
	}
	if len(path) == 0 {
		return turns, nil
	}
	rows, err := tx.Query(threadTurnsSQL, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck
	text := map[string]string{}
	for rows.Next() {
		var rid string
		var rt sql.NullString
		if err := rows.Scan(&rid, &rt); err != nil {
			return nil, err
		}
		text[rid] = rt.String
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, v := range path {
		mid, ok := v.(string)
		if !ok {
			continue
		}
		mt, ok := text[mid]
		if !ok {
			continue
		}
		delete(text, mid) // a path never holds an id twice; if it does, once
		o := jsonx.NewObject()
		o.Set("id", mid)
		o.Set("text", clipTurnText(mt))
		turns = append(turns, o)
	}
	return turns, nil
}

func (s *Service) turns(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	id := router.Param(r, "id")
	var turns []any
	if err := readTx(r.Context(), db, func(tx dbtx) (err error) {
		turns, err = readTurns(tx, id)
		logDefer(id, err)
		return err
	}); err != nil {
		return err
	}
	if turns == nil {
		httpx.Error(w, r, 404, "Thread not found")
		return nil
	}
	o := jsonx.NewObject()
	o.Set("turns", turns)
	httpx.JSON(w, r, 200, o)
	return nil
}
