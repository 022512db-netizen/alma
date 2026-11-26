//go:build contract

package contract

import (
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// G23: Recently Deleted (e8b0ddc6a), whichever server deletes. A plain
// DELETE and a batch delete put the chat in thread_trash, byte for byte
// the payload Node's JSON.stringify writes (the BOOLEAN is_generating as
// 0, keys in Node's order); ?permanent=1 and the Telegram clear-inactive
// sweep delete for good; the list, restore and purge answer the same.
// Seeded rows (ids ct-g23-trash-*) have fixed timestamps, so the payload
// is the same in every mode. The sweep also takes inactive Telegram chats
// an earlier test left (TestCtTelegramBrain's /new + /thread): its answer
// is read for the seeded chat only.
func TestCtTrashParityG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	const at = "2026-02-01T00:00:00.000Z"
	ids := []string{"ct-g23-trash-plain", "ct-g23-trash-perm", "ct-g23-trash-batch", "ct-g23-trash-tg"}
	clean := func() {
		ctExec(t, db, `PRAGMA foreign_keys = OFF`)
		ctExec(t, db, `DELETE FROM channel_mappings WHERE id LIKE 'ct-g23-trash-%'`)
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id LIKE 'ct-g23-trash-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-g23-trash-%'`)
		ctExec(t, db, `DELETE FROM thread_trash WHERE thread_id LIKE 'ct-g23-trash-%'`)
		ctExec(t, db, `PRAGMA foreign_keys = ON`)
	}
	clean()
	t.Cleanup(clean)
	for _, id := range ids {
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, '{"a":1}', ?, ?)`, id, "Trash <"+id+"> & co", at, at)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?)`,
			id+"-m1", id, `{"id":"`+id+`-m1","role":"user","parts":[{"type":"text","text":"hi <b>"}]}`, at, at, at)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, 1, 'call-1', ?, ?, ?, ?)`,
			id+"-m2", id, id+"-m1", `{"id":"`+id+`-m2","role":"assistant","parts":[]}`, at, at, at)
	}
	ctExec(t, db, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at)
		VALUES ('ct-g23-trash-map', 'telegram', 'chat-g23', 'u', 'ct-g23-trash-tg', 0, ?, ?)`, at, at)

	rec := &b32Rec{}
	state := func(label string) {
		for _, id := range ids {
			var threads, msgs, trashed int
			db.QueryRow(`SELECT COUNT(*) FROM chat_threads WHERE id = ?`, id).Scan(&threads)        //nolint:errcheck
			db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE thread_id = ?`, id).Scan(&msgs)   //nolint:errcheck
			db.QueryRow(`SELECT COUNT(*) FROM thread_trash WHERE thread_id = ?`, id).Scan(&trashed) //nolint:errcheck
			rec.line("%s: %s threads %d messages %d trashed %d", label, id, threads, msgs, trashed)
		}
		rows, err := db.Query(`SELECT thread_id, title, workspace_id, artifact_workspace_id, message_count, deleted_at, payload FROM thread_trash WHERE thread_id LIKE 'ct-g23-trash-%' ORDER BY thread_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, title, deleted, payload string
			var ws, aws *string
			var n int
			if err := rows.Scan(&id, &title, &ws, &aws, &n, &deleted, &payload); err != nil {
				t.Fatal(err)
			}
			d, err := time.Parse("2006-01-02T15:04:05.000Z", deleted)
			if err != nil || time.Since(d) > time.Minute || time.Since(d) < -time.Minute {
				t.Errorf("%s deleted_at %q: %v", id, deleted, err)
			}
			rec.line("  row %s title %q workspace %v %v count %d", id, title, ws != nil, aws != nil, n)
			rec.line("  payload %s", payload)
		}
	}
	list := func(label string) {
		res := c.get("/api/trash/threads").Want(200)
		var mine []string
		threads, _ := dig(res.JSON(), "threads").([]any)
		for _, e := range threads {
			m, _ := e.(map[string]any)
			if !strings.HasPrefix(str(m["id"]), "ct-g23-trash-") {
				continue
			}
			d, err1 := time.Parse(time.RFC3339Nano, str(m["deletedAt"]))
			x, err2 := time.Parse(time.RFC3339Nano, str(m["expiresAt"]))
			mine = append(mine, str(m["id"])+" "+str(m["title"])+" "+jsonStr(m["messageCount"])+" "+x.Sub(d).String())
			if err1 != nil || err2 != nil || len(m) != 5 {
				t.Errorf("entry %v", m)
			}
		}
		sort.Strings(mine) // deleted_at DESC ties within a millisecond
		rec.line("%s list: %s", label, strings.Join(mine, " | "))
	}

	// route: DELETE /api/threads/:id
	rec.resp("delete", c.del("/api/threads/ct-g23-trash-plain"), false)
	rec.resp("delete ?permanent=1", c.del("/api/threads/ct-g23-trash-perm?permanent=1"), false)
	// route: POST /api/threads/batch-delete
	rec.resp("batch", c.post("/api/threads/batch-delete", map[string]any{"threadIds": []any{"ct-g23-trash-batch"}}), false)
	// route: POST /api/channels/telegram/clear-inactive
	tg := c.post("/api/channels/telegram/clear-inactive", nil)
	tgBody := tg.Obj()
	tgDeleted, _ := tgBody["deleted"].([]any)
	var tgMine []string
	for _, id := range tgDeleted {
		if strings.HasPrefix(str(id), "ct-g23-trash-") {
			tgMine = append(tgMine, strconv.Quote(str(id)))
		}
	}
	if len(tgBody) != 2 || tgBody["deletedCount"] != float64(len(tgDeleted)) {
		t.Errorf("telegram clear: %s", tg.Body)
	}
	rec.line("telegram clear -> %d {\"deletedCount\":%d,\"deleted\":[%s]}", tg.Status, len(tgMine), strings.Join(tgMine, ","))
	state("deleted")
	list("deleted")

	// route: POST /api/trash/threads/:id/restore
	rec.resp("restore", c.post("/api/trash/threads/ct-g23-trash-plain/restore", nil), false)
	rec.resp("restore again", c.post("/api/trash/threads/ct-g23-trash-plain/restore", nil), false)
	rec.resp("restore permanent", c.post("/api/trash/threads/ct-g23-trash-perm/restore", nil), false)
	// route: DELETE /api/trash/threads/:id
	rec.resp("purge", c.del("/api/trash/threads/ct-g23-trash-batch"), false)
	rec.resp("purge again", c.del("/api/trash/threads/ct-g23-trash-batch"), false)
	rec.resp("purge sweep", c.del("/api/trash/threads/ct-g23-trash-tg"), false)
	state("restored")
	list("restored")
	goldenCompare(t, "trash-parity-g23.golden.txt", rec.lines)
}
