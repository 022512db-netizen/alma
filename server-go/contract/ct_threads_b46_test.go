//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"
)

// TestCtThreadsB46 deletes threads one at a time (an idle one, a missing
// one, one whose is_generating is 1, one whose metadata JSON.parse throws)
// and moves a source thread's channel mappings to a target thread with
// POST /api/threads/:id/switch (B46), with the rows read back after each
// step. Node, Go, go-proxy and TURNS share one golden.
func TestCtThreadsB46(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	var lines []string
	step := func(name string, r *ctResp) *ctResp {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
		return r
	}
	const at = "2026-02-01T00:00:00.000Z"
	t.Cleanup(func() {
		ctExec(t, db, `PRAGMA foreign_keys = OFF`)
		ctExec(t, db, `DELETE FROM channel_mappings WHERE id LIKE 'ct-b46-%' OR thread_id LIKE 'ct-b46-%'`)
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id LIKE 'ct-b46-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-b46-%'`)
		ctExec(t, db, `PRAGMA foreign_keys = ON`)
	})
	for _, th := range []struct {
		id, meta string
		gen      int
	}{
		{"ct-b46-gen", "", 1},
		{"ct-b46-bad", "{oops", 0},
		{"ct-b46-src", "", 0},
		{"ct-b46-dst", "", 0},
		{"ct-b46-old", "", 0},
	} {
		var meta any
		if th.meta != "" {
			meta = th.meta
		}
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, is_generating, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			th.id, "B46 "+th.id, meta, th.gen, at, at)
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?)`,
			th.id+"-m", th.id, `{"id":"`+th.id+`-m","role":"user","parts":[{"type":"text","text":"hi"}]}`, at, at, at)
	}
	count := func(name, q, id string) {
		var k int
		if err := db.QueryRow(q, id).Scan(&k); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+" "+itoa(k))
	}
	deleted := func(name, id string, mark int) {
		eventually(t, 10*time.Second, name+" thread_deleted", func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] == "thread_deleted" && dig(m, "data", "id") == id {
					return true
				}
			}
			return false
		})
		lines = append(lines, name+" ws thread_deleted")
	}

	// route: DELETE /api/threads/:id
	tid := str(ctThread(t, c, nil)["id"])
	n.add(tid, "<t>")
	mark := ws.mark()
	step("delete", c.del("/api/threads/"+esc(tid)))
	deleted("delete", tid, mark)
	count("delete rows", `SELECT COUNT(*) FROM chat_threads WHERE id = ?`, tid)
	step("delete get", c.get("/api/threads/"+esc(tid)))
	step("delete again", c.del("/api/threads/"+esc(tid)))
	step("delete missing", c.del("/api/threads/ct-b46-no-such-thread"))
	mark = ws.mark()
	step("delete generating", c.del("/api/threads/ct-b46-gen"))
	deleted("delete generating", "ct-b46-gen", mark)
	count("delete generating rows", `SELECT COUNT(*) FROM chat_messages WHERE thread_id = ?`, "ct-b46-gen")
	r := c.del("/api/threads/ct-b46-bad")
	lines = append(lines, "delete bad "+itoa(r.Status)+" "+itoa(strings.Count(string(r.Body), "Failed to delete thread")))
	count("delete bad rows", `SELECT COUNT(*) FROM chat_threads WHERE id = ?`, "ct-b46-bad")

	// route: POST /api/threads/:id/switch
	ctExec(t, db, `PRAGMA foreign_keys = OFF`)
	for _, m := range [][6]any{
		{"ct-b46-m1", "ct-b46-src", "telegram", "ct-b46-c1", "u1", 1},
		{"ct-b46-m2", "ct-b46-src", "discord", "ct-b46-c2", "u2", 0},
		{"ct-b46-m3", "ct-b46-dst", "telegram", "ct-b46-c1", "u1", 0},
		{"ct-b46-m4", "ct-b46-old", "telegram", "ct-b46-c1", "u1", 1},
		{"ct-b46-m5", "ct-b46-src", "feishu", "ct-b46-c3", "u3", 1},
		{"ct-b46-m6", "ct-b46-old", "telegram", "ct-b46-c9", "u9", 1},
	} {
		ctExec(t, db, `INSERT INTO channel_mappings (id, thread_id, platform, external_chat_id, external_user_id, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			m[0], m[1], m[2], m[3], m[4], m[5], at, at)
	}
	ctExec(t, db, `PRAGMA foreign_keys = ON`)
	const sw = "/api/threads/ct-b46-dst/switch"
	step("switch target missing", c.post("/api/threads/ct-b46-no-such-thread/switch", map[string]any{"sourceThreadId": "ct-b46-src"}))
	step("switch no body", c.post(sw, nil))
	step("switch empty", c.post(sw, map[string]any{"sourceThreadId": ""}))
	step("switch no mapping", c.post(sw, map[string]any{"sourceThreadId": "ct-b46-dst-nomaps"}))
	step("switch", c.post(sw, map[string]any{"sourceThreadId": "ct-b46-src"}))
	step("switch again", c.post(sw, map[string]any{"sourceThreadId": "ct-b46-src"}))
	rows, err := db.Query(`SELECT thread_id, platform, external_chat_id, is_active, updated_at = ?, created_at = ? FROM channel_mappings
		WHERE external_chat_id LIKE 'ct-b46-%' ORDER BY platform, external_chat_id, thread_id`, at, at)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var th, p, ch string
		var a, upd, cr int
		if err := rows.Scan(&th, &p, &ch, &a, &upd, &cr); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, "mapping "+th+" "+p+" "+ch+" active="+itoa(a)+" untouched="+itoa(upd)+" seeded="+itoa(cr))
	}
	rows.Close()

	if b24Turns() && b24HasLog(t) {
		needle := "[threads-b46] delete thread " + tid + ": deleted in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	if ctServer() == "go" && b24HasLog(t) {
		needle := "[threads-b46] switch ct-b46-src → ct-b46-dst: 2 mapping(s) in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "threads_b46.golden", lines)
}
