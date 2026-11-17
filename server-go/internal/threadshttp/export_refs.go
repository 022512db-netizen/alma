package threadshttp

import (
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ThreadRow is databaseService.getThreadById(id): nil when absent,
// httpx.ErrDefer where drizzle's JSON.parse would throw.
func ThreadRow(tx *sql.Tx, id string) (*jsonx.Object, error) {
	return threadsTable.One(tx, `WHERE "id" = ?`, id)
}

// ReadThread is databaseService.getThreadWithMessages(id) when that call
// would not write (see readThread): nil when the thread does not exist,
// httpx.ErrDefer whenever Node's read would repair or refresh anything.
func ReadThread(tx *sql.Tx, id string) (*jsonx.Object, error) {
	return readThread(tx, id)
}

// MessageBySlot is databaseService.resolveMessageBySlot(threadID, slotID):
// the newest row of the slot (or with that id), preferring one on the
// thread's active path; nil when there is none.
func MessageBySlot(tx *sql.Tx, threadID, slotID string) (*jsonx.Object, error) {
	rows, err := messagesTable.All(tx, `WHERE ("thread_id" = ? AND ("slot_id" = ? OR "id" = ?)) ORDER BY "created_at" DESC`, threadID, slotID, slotID)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	t, err := ThreadRow(tx, threadID)
	if err != nil {
		return nil, err
	}
	if t != nil {
		if meta, ok := jsonx.AsObject(t.Val("metadata")); ok {
			if path, ok := meta.Val("activePath").([]any); ok && len(path) > 0 {
				on := map[string]bool{}
				for _, v := range path {
					if s, ok := v.(string); ok {
						on[s] = true
					}
				}
				for _, r := range rows {
					if on[r.(*jsonx.Object).Val("id").(string)] {
						return r.(*jsonx.Object), nil
					}
				}
			}
		}
	}
	return rows[0].(*jsonx.Object), nil
}
