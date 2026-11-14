//go:build contract

package contract

import (
	"strconv"
	"testing"
)

// B35: POST /api/channels/telegram/clear-inactive, byte for byte. Seeded
// (ids ct-b35-tg-*): threads whose telegram mappings are all inactive, one
// that also has an active mapping, one mapped only on another platform, an
// inactive mapping whose thread is gone (foreign keys off), a thread whose
// is_generating is 1 (Node's deleteThreadCore, which does not check it) and
// one whose metadata JSON.parse throws (Node's 500, before anything is
// deleted). Go serves it with ALMA_GO_TURNS=1; elsewhere it defers.
func TestCtChannelsClearInactiveB35(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	const at = "2026-02-01T00:00:00.000Z"
	if res := c.post("/api/channels/telegram/clear-inactive?dryRun=1", nil); string(res.Body) != `{"count":0,"threadIds":[]}` {
		t.Fatalf("the sandbox has inactive telegram sessions the suite did not seed: %d %s", res.Status, res.Body)
	}
	threads := []struct {
		id, meta string
		gen      int
	}{
		{"ct-b35-tg-a", "", 0},
		{"ct-b35-tg-b", "", 0},
		{"ct-b35-tg-c", `{"x":1}`, 0},
		{"ct-b35-tg-gen", "", 1},
		{"ct-b35-tg-feishu", "", 0},
		{"ct-b35-tg-bad", "{oops", 0},
	}
	for _, th := range threads {
		var meta any
		if th.meta != "" {
			meta = th.meta
		}
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, is_generating, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			th.id, "B35 "+th.id, meta, th.gen, at, at)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?)`,
			th.id+"-m", th.id, `{"id":"`+th.id+`-m","role":"user","parts":[{"type":"text","text":"hi"}]}`, at, at, at)
	}
	t.Cleanup(func() {
		ctExec(t, db, `PRAGMA foreign_keys = OFF`)
		ctExec(t, db, `DELETE FROM channel_mappings WHERE id LIKE 'ct-b35-tg-%'`)
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id LIKE 'ct-b35-tg-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-b35-tg-%'`)
		ctExec(t, db, `PRAGMA foreign_keys = ON`)
	})
	ctExec(t, db, `PRAGMA foreign_keys = OFF`)
	for i, m := range []struct {
		platform, chat, thread string
		active                 int
	}{
		{"telegram", "chat-1", "ct-b35-tg-a", 0},
		{"telegram", "chat-1", "ct-b35-tg-b", 1},
		{"telegram", "chat-2", "ct-b35-tg-b", 0},
		{"telegram", "chat-3", "ct-b35-tg-c", 0},
		{"telegram", "chat-4", "ct-b35-tg-a", 0},
		{"telegram", "chat-5", "ct-b35-tg-gone", 0},
		{"telegram", "chat-6", "ct-b35-tg-gen", 0},
		{"feishu", "chat-7", "ct-b35-tg-feishu", 0},
		{"telegram", "chat-8", "ct-b35-tg-bad", 0},
	} {
		ctExec(t, db, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at)
			VALUES (?, ?, ?, 'u', ?, ?, ?, ?)`, "ct-b35-tg-"+strconv.Itoa(i), m.platform, m.chat, m.thread, m.active, at, at)
	}
	ctExec(t, db, `PRAGMA foreign_keys = ON`)

	rec := &b32Rec{}
	state := func(label string) {
		rows, err := db.Query(`SELECT id, thread_id FROM channel_mappings WHERE id LIKE 'ct-b35-tg-%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		var ms []string
		for rows.Next() {
			var id, th string
			if err := rows.Scan(&id, &th); err != nil {
				t.Fatal(err)
			}
			ms = append(ms, id+"="+th)
		}
		rows.Close()
		rows, err = db.Query(`SELECT id FROM chat_threads WHERE id LIKE 'ct-b35-tg-%' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		var ts []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ts = append(ts, id)
		}
		rows.Close()
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE thread_id LIKE 'ct-b35-tg-%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		rec.line("%s: mappings %v threads %v messages %d", label, ms, ts, n)
	}

	// route: POST /api/channels/telegram/clear-inactive
	rec.resp("dry, metadata JSON.parse throws", c.post("/api/channels/telegram/clear-inactive?dryRun=1", nil), false)
	rec.resp("clear, metadata JSON.parse throws", c.post("/api/channels/telegram/clear-inactive", map[string]any{}), false)
	state("after the 500s")
	ctExec(t, db, `UPDATE chat_threads SET metadata = '{}' WHERE id = 'ct-b35-tg-bad'`)
	rec.resp("dry (query)", c.post("/api/channels/telegram/clear-inactive?dryRun=1", nil), false)
	rec.resp("dry (body)", c.post("/api/channels/telegram/clear-inactive", map[string]any{"dryRun": true}), false)
	rec.resp("dry (query 1, body false)", c.post("/api/channels/telegram/clear-inactive?dryRun=1", map[string]any{"dryRun": false}), false)
	state("after the dry runs")
	// Not a candidate any more: its metadata is never read.
	ctExec(t, db, `UPDATE chat_threads SET metadata = '{oops' WHERE id = 'ct-b35-tg-bad'`)
	ctExec(t, db, `UPDATE channel_mappings SET is_active = 1 WHERE id = 'ct-b35-tg-8'`)
	rec.resp("clear (query true, body 1: not dry runs)", c.post("/api/channels/telegram/clear-inactive?dryRun=true", map[string]any{"dryRun": 1}), false)
	state("after the clear")
	rec.resp("clear again (no body)", c.post("/api/channels/telegram/clear-inactive", nil), false)
	rec.line("lines %s", strconv.Itoa(len(rec.lines)))
	goldenCompare(t, "channels-clear-inactive-b35.golden.txt", rec.lines)
}
