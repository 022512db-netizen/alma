package threadshttp

// B47: POST /api/messages/:messageId/reactions in Go (server.ts
// setMessageReaction): the emoji and op checks, getMessageById,
// applyReactionOp, updateMessageMetadata's merge and write in one
// transaction, then enrichMessageForBroadcast (slot, depth, version index
// and count) for the message_updated broadcast and the reply. A row that is
// a user participation gets updateMessageMetadata's time-clue indexing
// through threads-rt `time-clues`.
//
// Node keeps a body Go does not read the same way, a row Drizzle could not
// map or whose columns hold a lone surrogate, a message
// slimMessageForRenderer could rewrite (a file part, an image output), a
// metadata or usage value its spreads would turn into index keys, a
// sibling whose createdAt is not strict ISO (localeCompare), and a failed
// transaction (nothing was written).

import (
	"database/sql"
	"log"
	"net/http"
	"sort"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func registerB47(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/messages/:messageId/reactions", Group, true, s.setReaction)
}

// normalizeReactions is messageReactions.ts normalizeReactions.
func normalizeReactions(v any) []any {
	list, ok := v.([]any)
	out := []any{}
	if !ok {
		return out
	}
	seen := map[string]bool{}
	for _, item := range list {
		o, ok := jsonx.AsObject(item)
		if !ok {
			continue // a primitive's or an array's .emoji is undefined
		}
		emoji, ok := validReactionEmoji(o.Val("emoji"))
		if !ok || seen[emoji] {
			continue
		}
		seen[emoji] = true
		r := jsonx.NewObject()
		r.Set("emoji", emoji)
		at, _ := o.Val("reactedAt").(string)
		r.Set("reactedAt", at)
		if o.Val("by") == "assistant" {
			r.Set("by", "assistant")
		}
		out = append(out, r)
	}
	return out
}

// applyReaction is applyReactionOp; ok=false where it returns null (the
// cap). by "assistant" is Alma reacting (`alma react`): she takes back only
// a reaction she put there.
func applyReaction(current any, emoji, op, now, by string) ([]any, bool) {
	list := normalizeReactions(current)
	at := -1
	for i, r := range list {
		if r.(*jsonx.Object).Val("emoji") == emoji {
			at = i
			break
		}
	}
	if op == "remove" {
		if at < 0 || by == "assistant" && list[at].(*jsonx.Object).Val("by") != "assistant" {
			return list, true
		}
		return append(list[:at:at], list[at+1:]...), true
	}
	if at >= 0 {
		return list, true
	}
	if len(list) >= maxReactions {
		return nil, false
	}
	r := jsonx.NewObject()
	r.Set("emoji", emoji)
	r.Set("reactedAt", now)
	if by == "assistant" {
		r.Set("by", "assistant")
	}
	return append(list, r), true
}

// versionPlace is enrichMessageForBroadcast's sibling lookup over
// getMessageVersionInfoByThreadId (timestamp order, then a stable
// localeCompare sort on createdAt).
func versionPlace(tx dbtx, threadID, id, slot string) (idx, count int, err error) {
	rows, err := tx.Query(`SELECT "id", "slot_id", "created_at" FROM "chat_messages" WHERE "thread_id" = ? ORDER BY "timestamp" ASC`, threadID)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var sibs []lightRow
	for rows.Next() {
		var mid, sl, at any
		if err := rows.Scan(&mid, &sl, &at); err != nil {
			return 0, 0, errDefer
		}
		m := lightRow{}
		var ok bool
		if m.id, ok = mid.(string); !ok {
			return 0, 0, errDefer
		}
		if sl != nil {
			if m.slot, ok = sl.(string); !ok {
				return 0, 0, errDefer
			}
		}
		if m.slotKey() != slot {
			continue
		}
		if m.createdAt, ok = at.(string); !ok || !strictISO.MatchString(m.createdAt) {
			return 0, 0, errDefer
		}
		sibs = append(sibs, m)
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	sort.SliceStable(sibs, func(i, j int) bool { return sibs[i].createdAt < sibs[j].createdAt })
	for i, m := range sibs {
		if m.id == id {
			return i, len(sibs), nil
		}
	}
	return 0, len(sibs), nil
}

func (s *Service) setReaction(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	ctx := r.Context()
	id := router.Param(r, "messageId")
	in := jsonx.NewObject()
	if len(body) > 0 || over || r.Header.Get("Content-Encoding") != "" {
		var ok bool
		if in, ok = jsonBody(r, body, over); !ok {
			return httpx.ErrDefer
		}
	}
	emoji, ok := validReactionEmoji(in.Val("emoji"))
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "Invalid emoji")
		return nil
	}
	op, _ := in.Val("op").(string)
	by, _ := in.Val("by").(string)
	if op != "add" && op != "remove" {
		httpx.Error(w, r, http.StatusBadRequest, "op must be 'add' or 'remove'")
		return nil
	}
	var out *jsonx.Object
	missing, full, user := false, false, false
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		if bad, err := surrogateCols(tx, []string{id}); err != nil || bad {
			return errDefer
		}
		row, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
		if err != nil {
			return errDefer
		}
		if row == nil {
			missing = true
			return errDefer // nothing to write
		}
		if img, err := imageLike(row.Val("message")); err != nil || img {
			return errDefer
		}
		cur := row.Val("metadata")
		var reactions any
		if o, ok := jsonx.AsObject(cur); ok {
			reactions = o.Val("reactions")
		}
		now := dbrow.Now()
		next, ok := applyReaction(reactions, emoji, op, now, by)
		if !ok {
			full = true
			return errDefer
		}
		meta, ok := spreadBase(cur)
		if !ok {
			return errDefer
		}
		meta.Set("reactions", next)
		if u := meta.Val("usage"); jsonx.Truthy(u) {
			uo, ok := jsonx.AsObject(u)
			if !ok {
				return errDefer // {...usage} of a string or an array
			}
			meta.Set("usage", uo.Clone())
		}
		if _, err := tx.ExecContext(ctx, `UPDATE "chat_messages" SET "metadata" = ?, "updated_at" = ? WHERE "chat_messages"."id" = ?`,
			string(jsonx.Marshal(meta)), now, id); err != nil {
			return err
		}
		out, user, err = rereadForBroadcast(tx, id)
		return err
	})
	switch {
	case missing:
		httpx.Error(w, r, http.StatusNotFound, "Message not found")
		return nil
	case full:
		httpx.Error(w, r, http.StatusConflict, "Too many reactions on this message")
		return nil
	case err != nil:
		return httpx.ErrDefer
	}
	log.Printf("[threads-b47] reaction %s on %s in Go", op, id)
	if user {
		s.timeClues(ctx, id, "threads-b47") // G23: g23rt.go
	}
	s.broadcast(ctx, "message_updated", out)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}

// rereadForBroadcast is updateMessageMetadata's .returning() row run through
// enrichMessageForBroadcast (slot, depth, version index and count), and
// whether it is a user participation (its time-clue indexing).
func rereadForBroadcast(tx dbtx, id string) (*jsonx.Object, bool, error) {
	out, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
	if err != nil || out == nil {
		return nil, false, errDefer
	}
	user, err := userParticipation(out)
	if err != nil {
		return nil, false, err
	}
	thread, _ := out.Val("threadId").(string)
	slot, _ := out.Val("slotId").(string)
	if slot == "" {
		slot = id
	}
	idx, count, err := versionPlace(tx, thread, id, slot)
	if err != nil {
		return nil, false, err
	}
	em, ok := spreadBase(out.Val("metadata"))
	if !ok {
		return nil, false, errDefer
	}
	em.Set("slotId", slot)
	em.Set("depth", out.Val("depth"))
	em.Set("versionIndex", float64(idx))
	em.Set("versionCount", float64(count))
	out.Set("metadata", em)
	return out, user, nil
}
