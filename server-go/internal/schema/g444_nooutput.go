package schema

import (
	"database/sql"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgindex"
	"github.com/yetone/alma/server-go/internal/nooutput"
)

// surrogateEscape: a lone surrogate escape reads differently in Go than in
// V8, so a row holding one leaves the step to Node.
func surrogateEscape(s string) bool {
	s = strings.ToLower(s)
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// removeNoOutputNotices is electron/personal/noOutputCleanup.ts
// removeNoOutputNotices: each notice is spliced out of its thread (its
// children re-parented to its nearest kept ancestor, its id dropped from
// the active path) in one transaction per thread, then its search row and
// reference links go. ok=false, with nothing written, where Go could read
// a row differently from V8.
func (m *migrator) removeNoOutputNotices() (removed, threads int, ok bool) {
	type notice struct {
		id     string
		parent sql.NullString
	}
	rows, err := m.conn.QueryContext(m.ctx, `SELECT id, thread_id, parent_id, message, metadata FROM chat_messages WHERE json_extract(metadata, '$.personal') IS NOT NULL AND length(message) < 4000`)
	if err != nil {
		panic(migErr{err})
	}
	byThread := map[string][]notice{}
	var order []string
	odd := false
	for rows.Next() {
		var id, thread, parent, msg, meta sql.NullString
		if err := rows.Scan(&id, &thread, &parent, &msg, &meta); err != nil {
			rows.Close()
			panic(migErr{err})
		}
		mv, err := jsonx.Parse([]byte(msg.String))
		if err != nil {
			continue
		}
		var md any
		if meta.String != "" {
			if md, err = jsonx.Parse([]byte(meta.String)); err != nil {
				continue
			}
		}
		if !nooutput.IsNotice(mv, md) {
			continue
		}
		if surrogateEscape(msg.String) {
			odd = true
		}
		if _, seen := byThread[thread.String]; !seen {
			order = append(order, thread.String)
		}
		byThread[thread.String] = append(byThread[thread.String], notice{id.String, parent})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		panic(migErr{err})
	}
	if odd {
		return 0, 0, false
	}
	// A thread whose metadata Go would write back differently is left whole.
	metas := map[string]sql.NullString{}
	for _, t := range order {
		var meta sql.NullString
		err := m.conn.QueryRowContext(m.ctx, `SELECT metadata FROM chat_threads WHERE id = ?`, t).Scan(&meta)
		if err != nil && err != sql.ErrNoRows {
			panic(migErr{err})
		}
		if surrogateEscape(meta.String) {
			return 0, 0, false
		}
		metas[t] = meta
	}

	for _, t := range order {
		notices := byThread[t]
		ids := map[string]bool{}
		parentOf := map[string]sql.NullString{}
		for _, n := range notices {
			ids[n.id] = true
			parentOf[n.id] = n.parent
		}
		// A notice's parent may itself be a removed notice: walk up to a kept one.
		kept := func(id sql.NullString) any {
			for id.Valid && id.String != "" && ids[id.String] {
				id = parentOf[id.String]
			}
			if !id.Valid {
				return nil
			}
			return id.String
		}
		m.must(`BEGIN`)
		err := m.run(func() {
			for _, n := range notices {
				m.must(`UPDATE chat_messages SET parent_id = ? WHERE parent_id = ?`, kept(n.parent), n.id)
				m.must(`DELETE FROM chat_messages WHERE id = ?`, n.id)
			}
			if meta := metas[t]; meta.String != "" {
				v, err := jsonx.Parse([]byte(meta.String))
				if o, isObj := jsonx.AsObject(v); err == nil && isObj {
					if path, isArr := o.Val("activePath").([]any); isArr {
						next := []any{}
						for _, id := range path {
							if s, isStr := id.(string); isStr && ids[s] {
								continue
							}
							next = append(next, id)
						}
						o.Set("activePath", next)
						m.must(`UPDATE chat_threads SET metadata = ? WHERE id = ?`, jsonx.MarshalString(o), t)
					}
				}
			}
			m.must(`COMMIT`)
		})
		if err != nil {
			m.must(`ROLLBACK`)
			panic(migErr{err})
		}
		for _, n := range notices {
			if err := msgindex.DeleteFTS(m.ctx, m.conn, n.id); err != nil {
				m.log("Error deleting FTS for message")
			}
			m.conn.ExecContext(m.ctx, `DELETE FROM reference_links WHERE message_id = ?`, n.id)
		}
		removed += len(notices)
	}
	return removed, len(order), true
}
