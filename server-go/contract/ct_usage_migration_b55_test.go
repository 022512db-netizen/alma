//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestCtUsageMigrationB55 runs the usage migration (B55) from a reset
// status row: a value better-sqlite3 cannot bind fails the batch (its
// message and the usage_migration_progress broadcast), then a rerun copies
// metadata.usage into usage_records (a string count, a total given or
// added, a usage that is not an object, a message whose thread is gone, a
// record already there). Node, Go, go-proxy and TURNS share one golden.
func TestCtUsageMigrationB55(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	n := newB22Norm()
	var lines []string
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM usage_records WHERE message_id LIKE 'ct-b55-%'`)
		ctExec(t, db, `DELETE FROM chat_messages WHERE id LIKE 'ct-b55-%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE 'ct-b55-%'`)
	})
	// Another test's run settles first.
	eventually(t, 30*time.Second, "no migration running", func() bool {
		return str(c.get("/api/usage/migration-status").Want(200).Obj()["status"]) != "running"
	})
	th := func(id string, model any) {
		ctExec(t, db, `INSERT INTO chat_threads (id, title, model, metadata, created_at, updated_at) VALUES (?, 'B55', ?, '{"activePath":[],"_activePathRebuilt":true}', '2001-01-01T00:00:00.000Z', '2001-01-01T00:00:00.000Z')`, id, model)
	}
	th("ct-b55-t1", "ct-b55-p:ct-b55-m")
	th("ct-b55-t2", nil)
	msg := func(id, thread, ts, meta string) {
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, metadata, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?, ?)`,
			id, thread, `{"id":"`+id+`","role":"assistant","parts":[]}`, ts, meta, ts, ts)
	}
	msg("ct-b55-a", "ct-b55-t1", "2001-05-01T10:00:00.000Z", `{"usage":{"inputTokens":10,"outputTokens":5,"cachedInputTokens":2,"cacheWriteInputTokens":3,"reasoningTokens":1}}`)
	msg("ct-b55-b", "ct-b55-t1", "2001-05-02T10:00:00.000Z", `{"usage":{"inputTokens":"7","outputTokens":3}}`)
	msg("ct-b55-c", "ct-b55-t2", "2001-05-03", `{"usage":{"totalTokens":99,"inputTokens":1.5}}`)
	msg("ct-b55-d", "ct-b55-t2", "2001-05-04T00:00:00Z", `{"usage":5}`)
	msg("ct-b55-e", "ct-b55-t1", "2001-05-05T00:00:00Z", `{"usage":{"inputTokens":true}}`)
	msg("ct-b55-f", "ct-b55-t1", "2001-05-06T00:00:00Z", `{"usage":null,"x":1}`)
	ctExec(t, db, `INSERT INTO usage_records (id, message_id, thread_id, model, date, input_tokens, timestamp, created_at) VALUES ('usage_ct-b55-a', 'ct-b55-a', 'ct-b55-t1', 'kept', '2001-05-01', 4321, 'x', 'x')`)

	ws := wsDial(t, "/ws/threads")
	progress := func(mark int, status string) map[string]any {
		t.Helper()
		ev := ws.waitFor(mark, 60*time.Second, "usage_migration_progress "+status, func(m map[string]any) bool {
			return m["type"] == "usage_migration_progress" && dig(m, "data", "status") == status
		})
		d, _ := ev["data"].(map[string]any)
		return map[string]any{"keys": strings.Join(sortedKeys(d), ","), "error": d["error"], "hasStart": d["startedAt"] != nil, "done": d["completedAt"] != nil}
	}
	start := func(name string) int {
		t.Helper()
		ctExec(t, db, `UPDATE usage_migration_status SET status = 'pending', error_message = NULL, completed_at = NULL WHERE id = 1`)
		mark := ws.mark()
		// route: POST /api/usage/start-migration
		r := c.post("/api/usage/start-migration", nil).Want(200)
		lines = append(lines, name+" start "+string(r.Body))
		return mark
	}

	mark := start("bind")
	ev := progress(mark, "failed")
	b, _ := json.Marshal(ev)
	lines = append(lines, "bind broadcast "+string(b))
	st := c.get("/api/usage/migration-status").Want(200).Obj()
	lines = append(lines, fmt.Sprintf("bind status %v error %v", st["status"], st["error"]))

	ctExec(t, db, `UPDATE chat_messages SET metadata = '{"usage":{"inputTokens":2}}' WHERE id = 'ct-b55-e'`)
	mark = start("rerun")
	ev = progress(mark, "completed")
	b, _ = json.Marshal(ev)
	lines = append(lines, "rerun broadcast "+string(b))
	st = c.get("/api/usage/migration-status").Want(200).Obj()
	lines = append(lines, fmt.Sprintf("rerun status %v progress=total %v percentage %v", st["status"], st["progress"] == st["total"], st["percentage"]))

	rs, err := db.Query(`SELECT id, thread_id, quote(model), quote(provider_id), date, quote(input_tokens), output_tokens, cached_input_tokens, cache_write_input_tokens, reasoning_tokens, quote(total_tokens), timestamp, created_at FROM usage_records WHERE message_id LIKE 'ct-b55-%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	for rs.Next() {
		v := make([]any, 13)
		p := make([]any, 13)
		for i := range v {
			p[i] = &v[i]
		}
		if err := rs.Scan(p...); err != nil {
			t.Fatal(err)
		}
		created := fmt.Sprint(v[12])
		if created != "x" {
			if _, err := time.Parse("2006-01-02T15:04:05.000Z", created); err != nil {
				t.Fatalf("created_at %q", created)
			}
			v[12] = "<now>"
		}
		lines = append(lines, "record "+n.str(strings.TrimSpace(fmt.Sprintln(v...))))
	}
	if ctServer() == "go" && b24HasLog(t) {
		needle := "[UsageMigration] Starting background migration in Go (B55)"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 2 })
	}
	goldenCompare(t, "usage_migration_b55.golden", lines)
}
