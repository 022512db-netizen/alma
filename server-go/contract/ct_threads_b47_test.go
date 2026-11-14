//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestCtThreadsB47 adds and removes emoji reactions on messages (POST
// /api/messages/:messageId/reactions, B47): the checks, the cap, the merge
// into stored metadata, the enriched reply and message_updated broadcast.
// Node, Go, go-proxy and TURNS share one golden.
func TestCtThreadsB47(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	var lines []string
	step := func(name string, r *ctResp) *ctResp {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
		return r
	}
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id = 'ct-b47-t'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id = 'ct-b47-t'`)
	})
	ctExec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('ct-b47-t', 'B47', '2026-02-01T00:00:00.000Z', '2026-02-01T00:00:00.000Z')`)
	for _, m := range [][4]string{
		{"ct-b47-u", "", `{"id":"ct-b47-u","role":"user","parts":[{"type":"text","text":"hi"}]}`, `{"ctKeep":true}`},
		{"ct-b47-a1", "", `{"id":"ct-b47-a1","role":"assistant","parts":[{"type":"text","text":"one"}]}`, ``},
		{"ct-b47-a2", "ct-b47-a1", `{"id":"ct-b47-a2","role":"assistant","parts":[{"type":"text","text":"two"}]}`,
			`{"model":"m","reactions":[{"emoji":"🎉","reactedAt":"r","by":"assistant"},{"emoji":"🎉"},"x",{"emoji":"no"}],"usage":{"inputTokens":1}}`},
	} {
		var slot, meta any
		if m[1] != "" {
			slot = m[1]
		}
		if m[3] != "" {
			meta = m[3]
		}
		at := "2026-02-01T00:00:0" + itoa(len(lines)) + ".000Z"
		lines = append(lines, "seed "+m[0])
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, slot_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, 'ct-b47-t', ?, 0, ?, ?, ?, ?, ?)`,
			m[0], slot, m[2], meta, at, at, at)
	}
	stored := func(name, id string) {
		var meta *string
		if err := db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = ?`, id).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		v := "null"
		if meta != nil {
			v = n.str(*meta)
		}
		lines = append(lines, name+" stored "+v)
	}
	// updated waits for the message_updated that carries the reactions the
	// step answered with: a no-op step just before the mark (cap present)
	// may still broadcast its unchanged row after it.
	updated := func(name, id string, mark int, r *ctResp) {
		var resp map[string]any
		_ = json.Unmarshal(r.Body, &resp)
		want, _ := json.Marshal(dig(resp, "metadata", "reactions"))
		var got map[string]any
		eventually(t, 10*time.Second, name+" message_updated", func() bool {
			for _, m := range ws.since(mark) {
				if m["type"] != "message_updated" || dig(m, "data", "id") != id {
					continue
				}
				if b, _ := json.Marshal(dig(m, "data", "metadata", "reactions")); string(b) == string(want) {
					got = m
					return true
				}
			}
			return false
		})
		b, _ := json.Marshal(dig(got, "data", "metadata"))
		lines = append(lines, name+" ws "+n.str(string(b)))
	}
	const a2 = "/api/messages/ct-b47-a2/reactions"

	// route: POST /api/messages/:messageId/reactions
	step("no body", c.post(a2, nil))
	step("not emoji", c.post(a2, map[string]any{"emoji": "x", "op": "add"}))
	step("spaced", c.post(a2, map[string]any{"emoji": " 👍", "op": "add"}))
	step("number", c.post(a2, map[string]any{"emoji": 5, "op": "add"}))
	step("no op", c.post(a2, map[string]any{"emoji": "👍"}))
	step("bad op", c.post(a2, map[string]any{"emoji": "👍", "op": "toggle"}))
	step("missing", c.post("/api/messages/ct-b47-none/reactions", map[string]any{"emoji": "👍", "op": "add"}))
	mark := ws.mark()
	r := step("add", c.post(a2, map[string]any{"emoji": "👍", "op": "add"}))
	updated("add", "ct-b47-a2", mark, r)
	stored("add", "ct-b47-a2")
	step("add again", c.post(a2, map[string]any{"emoji": "👍", "op": "add"}))
	step("remove", c.post(a2, map[string]any{"emoji": "🎉", "op": "remove"}))
	step("remove absent", c.post(a2, map[string]any{"emoji": "🎉", "op": "remove"}))
	stored("remove", "ct-b47-a2")
	step("flag", c.post("/api/messages/ct-b47-a1/reactions", map[string]any{"emoji": "🇯🇵", "op": "add"}))
	stored("flag", "ct-b47-a1")

	var list []string
	for i := 0; i < 12; i++ {
		list = append(list, `{"emoji":"`+string(rune(0x1F600+i))+`","reactedAt":"r"}`)
	}
	ctExec(t, db, `UPDATE chat_messages SET metadata = ? WHERE id = 'ct-b47-u'`, `{"ctKeep":true,"reactions":[`+strings.Join(list, ",")+`]}`)
	const u = "/api/messages/ct-b47-u/reactions"
	step("cap", c.post(u, map[string]any{"emoji": "👍", "op": "add"}))
	step("cap present", c.post(u, map[string]any{"emoji": "😀", "op": "add"}))
	mark = ws.mark()
	r = step("user remove", c.post(u, map[string]any{"emoji": "😀", "op": "remove"}))
	updated("user remove", "ct-b47-u", mark, r)
	stored("user remove", "ct-b47-u")

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[threads-b47] reaction remove on ct-b47-u in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "threads_b47.golden", lines)
}
