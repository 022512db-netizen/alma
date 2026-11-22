package threadshttp

import (
	"context"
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

// ReadThreadLive is ReadThread that also reads a thread whose turn is
// running (its stored rows, as getThreadWithMessages does then).
func ReadThreadLive(tx *sql.Tx, id string) (*jsonx.Object, error) {
	return readThread(tx, id, true)
}

// UpdateThread is databaseService.updateThread(id, updates) inside tx
// (metadata merged, the path check, updatedAt unless skipUpdatedAt): the
// row after, nil when the thread is gone; httpx.ErrDefer where Node's
// update would differ.
func UpdateThread(tx *sql.Tx, id string, updates *jsonx.Object, skipUpdatedAt bool) (*jsonx.Object, error) {
	return updateRow(tx, id, updates, skipUpdatedAt)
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

// WriteTx is writeTx: fn in one transaction on a connection with
// foreign_keys on; any error rolls back and comes back as httpx.ErrDefer.
func WriteTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	return writeTx(ctx, db, fn)
}

// MarkRecipeState is references/recipes.ts markRecipeState inside tx:
// thread.metadata.recipeState[recipeID] = value, written through
// updateThread(…, {skipUpdatedAt: true}). A missing thread is a no-op;
// httpx.ErrDefer where Node's spread or assignment would differ.
func MarkRecipeState(tx *sql.Tx, threadID, recipeID, value string) error {
	if recipeID == "__proto__" {
		return errDefer // the assignment sets the prototype
	}
	t, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
	if err != nil || t == nil {
		return err
	}
	meta, ok := spreadBase(t.Val("metadata"))
	if !ok {
		return errDefer
	}
	state, ok := spreadBase(meta.Val("recipeState"))
	if !ok {
		return errDefer
	}
	state.Set(recipeID, value)
	meta.Set("recipeState", state)
	updates := jsonx.NewObject()
	updates.Set("metadata", meta)
	_, err = updateRow(tx, threadID, updates, true)
	return err
}
