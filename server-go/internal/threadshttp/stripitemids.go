package threadshttp

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// StripStaleItemIDs is MessageBridge.stripStaleItemIds(threadId), the
// "Item with id … not found" recovery: every part's
// providerMetadata.<key>.itemId and providerOptions.<key>.itemId (when
// truthy) is removed, each changed row rewritten as addMessage rewrites an
// existing one (the message, the gallery sync — no images here, so its
// rows go), in one transaction. It answers the id of the thread's last
// assistant row (by timestamp, "" when none) and the rows it rewrote, whose
// FTS entries and reference links the caller rebuilds (msgindex.Reindex).
// httpx.ErrDefer, with nothing written, wherever Node's call would read or
// write otherwise: a message stored as a string or not an object, parts
// that are not an array, a part that is null, a row whose id is not
// `${threadId}--${message.id}` (addMessage would insert), a changed row
// with images or lone surrogate escapes.
func StripStaleItemIDs(ctx context.Context, db *sql.DB, threadID string) (lastAssistantID string, rewritten []string, err error) {
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		lastAssistantID, rewritten = "", nil
		rows, err := messagesTable.All(tx, `WHERE "thread_id" = ? ORDER BY "timestamp" ASC`, threadID)
		if err != nil {
			return err
		}
		type change struct {
			id  string
			msg *jsonx.Object
		}
		var changes []change
		for _, r := range rows {
			row, ok := jsonx.AsObject(r)
			if !ok {
				return errDefer
			}
			id, _ := row.Val("id").(string)
			msg, ok := jsonx.AsObject(row.Val("message"))
			if !ok {
				return errDefer
			}
			if msg.Val("role") == "assistant" && !jsonx.Truthy(row.Val("parentToolCallId")) {
				lastAssistantID = id
			}
			ps := msg.Val("parts")
			if !jsonx.Truthy(ps) {
				continue
			}
			list, ok := ps.([]any)
			if !ok {
				return errDefer
			}
			modified := false
			for _, p := range list {
				if p == nil {
					return errDefer
				}
				po, ok := jsonx.AsObject(p)
				if !ok {
					continue
				}
				for _, field := range []string{"providerMetadata", "providerOptions"} {
					m, ok := jsonx.AsObject(po.Val(field))
					if !ok {
						continue
					}
					for _, k := range m.Keys() {
						if e, ok := jsonx.AsObject(m.Val(k)); ok && jsonx.Truthy(e.Val("itemId")) {
							e.Delete("itemId")
							modified = true
						}
					}
				}
			}
			if !modified {
				continue
			}
			if uiID, ok := msg.Val("id").(string); !ok || id != threadID+"--"+uiID {
				return errDefer
			}
			if img, err := imageLike(msg); err != nil || img {
				return errDefer
			}
			changes = append(changes, change{id, msg})
		}
		ids := make([]string, len(changes))
		for i, c := range changes {
			ids[i] = c.id
		}
		if bad, err := surrogateCols(tx, ids); err != nil || bad {
			return errDefer
		}
		for _, c := range changes {
			if _, err := tx.ExecContext(ctx, `UPDATE "chat_messages" SET "message" = ? WHERE "chat_messages"."id" = ?`, jsonx.MarshalString(c.msg), c.id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, c.id); err != nil {
				return err
			}
		}
		rewritten = ids
		return nil
	})
	return lastAssistantID, rewritten, err
}
