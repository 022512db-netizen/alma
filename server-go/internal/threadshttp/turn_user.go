package threadshttp

// Turn begin S4a (PLAN.md "S4"): the user row a Go turn begins with, saved
// in Go — prepareTurn's step 1 (electron/server.ts) up to the history read:
//
//   - persistUIMessageImages (PersistImages: turns' row-images port);
//   - the insert position: the edited row's parent, slot and depth (a
//     replaceMessageId), else the activePath's last id and length;
//   - the insert (msgtree.Insert: one transaction, CLAUDE.md rule 9);
//   - indexInsertedMessage's gallery sync (a user row: its rows deleted)
//     and FTS + reference links (Reindex);
//   - the message_added of enrichMessageForBroadcast, pushed on the bridge
//     socket ahead of the answer, so Node sends it where its own was.
//
// The time clues are read by Go after the answer (S4b, threads.ReadTimeClues);
// Node keeps the title scheduling
// (its title chain orders the user-message pass before the completion
// pass; with the Go title path on it is Go's /turn/title anyway) and
// everything after the history read. Whatever Go cannot reproduce falls back before a write
// (images Node persists, a missing edit target, an existing row) or, after
// the commit, leaves the indexing and the broadcast to Node.

import (
	"context"
	"database/sql"
	"log"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

// UserSaveEnabled: turn begin S4a is on.
func UserSaveEnabled() bool {
	return os.Getenv("ALMA_NODE_GEN_USER_SAVE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// TimeCluesEnabled: turn begin S4b is on — the user row Go saved has its
// time clues read in Go (refs.IndexMessageTimeClues).
func TimeCluesEnabled() bool {
	return UserSaveEnabled() && os.Getenv("ALMA_NODE_GEN_TIME_CLUES") != "1"
}

// UserSaveEnv tells Node to send a Go turn's user row to Go.
const UserSaveEnv = "ALMA_GO_USER_SAVE"

// UserSaveChildEnv sets UserSaveEnv=1 when Go streams turns and S4a is on.
func UserSaveChildEnv(env []string, goTurns bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, UserSaveEnv+"=") {
			out = append(out, kv)
		}
	}
	if goTurns && UserSaveEnabled() {
		out = append(out, UserSaveEnv+"=1")
	}
	return out
}

// SaveTurnUser answers one user_save frame (threads.UserSaveFunc).
func (s *Service) SaveTurnUser(ctx context.Context, in *jsonx.Object, push func(ctx context.Context, typ string, data any) error, committed func(threadID, rowID, message string)) *jsonx.Object {
	out := jsonx.NewObject()
	threadID, _ := in.Val("threadId").(string)
	fail := func(why string) *jsonx.Object {
		log.Printf("[turns-s4] thread %s: user row left to Node (%s)", threadID, why)
		out.Set("ok", false)
		out.Set("fallback", why)
		return out
	}
	db, err := s.db()
	if err != nil || s.PersistImages == nil || s.Reindex == nil {
		return fail("off")
	}
	text, _ := in.Val("message").(string)
	meta, _ := in.Val("metadata").(string)
	if threadID == "" || text == "" || meta == "" {
		return fail("frame")
	}
	participation, _ := in.Val("userParticipation").(bool)
	replace, _ := in.Val("replaceMessageId").(string)

	stored, ok := s.PersistImages([]byte(text))
	if !ok {
		return fail("images")
	}
	v, err := jsonx.Parse(stored)
	msg, isObj := jsonx.AsObject(v)
	if err != nil || !isObj {
		return fail("message")
	}
	uiID, _ := msg.Val("id").(string)
	if uiID == "" || msg.Val("role") != "user" {
		return fail("message")
	}
	rowID := threadID + "--" + uiID
	req := msgtree.Request{
		ThreadID: threadID, Row: msgtree.Row{ID: rowID, Message: string(stored), Metadata: meta, SlotID: rowID},
		AppendToActivePath: true, UserParticipation: participation, Role: "user",
	}
	if replace != "" {
		target, err := messagesTable.One(db, `WHERE "id" = ?`, replace)
		if err != nil || target == nil {
			return fail("target") // Node throws 'Target message for replace not found'
		}
		switch p := target.Val("parentId").(type) {
		case nil:
		case string:
			req.Row.ParentID = &p
		default:
			return fail("target")
		}
		req.Row.SlotID = replace
		if sl, ok := target.Val("slotId").(string); ok {
			req.Row.SlotID = sl
		}
		d, ok := target.Val("depth").(float64)
		if !ok {
			return fail("target")
		}
		req.Row.Depth = d
		req.ReplaceAt = replace
	} else {
		th, err := threadsTable.One(db, `WHERE "id" = ?`, threadID)
		if err != nil {
			return fail("thread")
		}
		var path []any
		if th != nil {
			if m, ok := jsonx.AsObject(th.Val("metadata")); ok {
				path, _ = m.Val("activePath").([]any)
			}
		}
		if n := len(path); n > 0 {
			last, ok := path[n-1].(string)
			if !ok {
				return fail("path")
			}
			req.Row.ParentID = &last
		}
		req.Row.Depth = float64(len(path))
		// A steer (steer_user.go) reads its parent inside the transaction,
		// as steerActiveGeneration's write does (B27): steers sent together
		// chain in send order.
		req.ParentFromPath = in.Val("parentFromPath") == true
	}
	if err := msgtree.Insert(ctx, db, req); err != nil {
		return fail("insert: " + err.Error())
	}
	if committed != nil {
		committed(threadID, rowID, string(stored))
	}
	out.Set("ok", true)
	out.Set("id", rowID)
	out.Set("broadcast", false)

	// indexInsertedMessage: the gallery sync, then FTS + reference links.
	if _, err := db.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, rowID); err != nil {
		log.Printf("[turns-s4] thread %s: gallery sync of %s: %v — Node indexes it", threadID, rowID, err)
		return out
	}
	handled, err := s.Reindex(ctx, db, rowID)
	if !handled {
		return out
	}
	if err != nil {
		log.Printf("Error updating FTS for message: %v", err)
	}
	row, ok := s.enrichedRow(ctx, db, rowID)
	if !ok {
		log.Printf("[turns-s4] thread %s: %s indexed in Go; Node broadcasts it", threadID, rowID)
		return out
	}
	if err := push(ctx, "message_added", row); err != nil {
		log.Printf("[turns-s4] thread %s: message_added of %s: %v — Node broadcasts it", threadID, rowID, err)
		return out
	}
	out.Set("broadcast", true)
	log.Printf("[turns-s4] thread %s: user row %s saved in Go", threadID, rowID)
	return out
}

// enrichedRow is enrichMessageForBroadcast of the row id: its metadata
// gains slotId, depth, versionIndex and versionCount. ok=false where
// slimMessageForRenderer could change it (a tool image output) or a read
// is not Node's.
func (s *Service) enrichedRow(ctx context.Context, db *sql.DB, id string) (*jsonx.Object, bool) {
	var row *jsonx.Object
	err := readTx(ctx, db, func(tx dbtx) error {
		var err error
		if row, err = messagesTable.One(tx, `WHERE "id" = ?`, id); err != nil || row == nil {
			return errDefer
		}
		msg, ok := jsonx.AsObject(row.Val("message"))
		if !ok {
			return errDefer
		}
		parts, _ := msg.Val("parts").([]any)
		for _, p := range parts {
			if part, ok := jsonx.AsObject(p); ok {
				if typ, _ := part.Val("type").(string); strings.HasPrefix(typ, "tool-") || typ == "dynamic-tool" {
					return errDefer
				}
			}
		}
		thread, _ := row.Val("threadId").(string)
		slot, _ := row.Val("slotId").(string)
		if slot == "" {
			slot = id
		}
		idx, count, err := versionPlace(tx, thread, id, slot)
		if err != nil {
			return errDefer
		}
		em, ok := spreadBase(row.Val("metadata"))
		if !ok {
			return errDefer
		}
		em.Set("slotId", slot)
		depth, ok := row.Val("depth").(float64)
		if !ok {
			depth = 0
		}
		em.Set("depth", depth)
		em.Set("versionIndex", float64(idx))
		em.Set("versionCount", float64(count))
		row.Set("metadata", em)
		return nil
	})
	return row, err == nil
}
