package threadshttp

import (
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// b30Gate is a fake genreg write gate.
type b30Gate struct {
	mu     sync.Mutex
	busy   bool
	opened int
	ended  int
}

func (g *b30Gate) begin(string) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy {
		return nil, false
	}
	g.opened++
	return func() { g.mu.Lock(); g.ended++; g.mu.Unlock() }, true
}

// TestB30Notify: with the write gate (TURNS) Go writes the idle notice row
// itself — threadNoticeCore's row, in one transaction with the path append —
// asks Node to index and broadcast it, and answers {ok, messageId}. A busy
// gate is a 409 with no write; is_generating set (a turn Node started) is
// Node's B29 write.
func TestB30Notify(t *testing.T) {
	node, _, svc, obj, _ := setupB29(t)
	db := svc.DB()
	gate := &b30Gate{}
	svc.BeginWrite = gate.begin

	got := obj("POST", "/api/threads/t/notify", "{\"text\":\"\\u3000 hi <&> \\u2028 x \\n\"}", 200)
	if strings.Join(got.Keys(), ",") != "ok,messageId" || got.Val("ok") != true {
		t.Fatalf("answer = %s", jsonx.Marshal(got))
	}
	id := got.Val("messageId").(string)
	ui, ok := strings.CutPrefix(id, "t--")
	if !ok || len(ui) < 9 {
		t.Fatalf("id = %q", id)
	}
	var message, metadata, slot string
	var parent, ptc sql.NullString
	var depth int
	if err := db.QueryRow(`SELECT message, metadata, parent_id, slot_id, depth, parent_tool_call_id FROM chat_messages WHERE id = ?`, id).
		Scan(&message, &metadata, &parent, &slot, &depth, &ptc); err != nil {
		t.Fatal(err)
	}
	want := `{"id":"` + ui + `","role":"assistant","parts":[{"type":"text","text":"hi <&> ` + "\u2028" + ` x"}],"metadata":{"threadNotice":true}}`
	if message != want || metadata != "{}" || parent.String != "a" || slot != id || depth != 0 || ptc.Valid {
		t.Fatalf("row: message=%s metadata=%s parent=%v slot=%s depth=%d ptc=%v", message, metadata, parent, slot, depth, ptc)
	}
	var meta string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"activePath":["u","a","`+id+`"]`) {
		t.Fatalf("thread metadata = %s", meta)
	}
	op := node.last(t)
	if op.Val("op") != "notice-added" || op.Val("threadId") != "t" || op.Val("messageId") != id {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
	if gate.opened != 1 || gate.ended != 1 {
		t.Fatalf("gate opened %d ended %d", gate.opened, gate.ended)
	}

	// The gate says busy (a claim came first): 409, nothing written.
	gate.busy = true
	n := node.count()
	obj("POST", "/api/threads/t/notify", `{"text":"hi"}`, 409)
	if node.count() != n {
		t.Fatal("Node called for a busy gate")
	}
	gate.busy = false

	// A turn Node started (is_generating) before Go heard of it: Go writes
	// nothing and Node's one-step write decides.
	exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
	node.resp = func(*jsonx.Object) *jsonx.Object {
		return statusBody(409, map[string]any{"error": "Thread is generating"})
	}
	obj("POST", "/api/threads/t/notify", `{"text":"hi"}`, 409)
	if op := node.last(t); op.Val("op") != "notify" || op.Val("goBusy") != false {
		t.Fatalf("op = %s", jsonx.Marshal(op))
	}
	var rows int
	_ = db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE thread_id = 't'`).Scan(&rows)
	if rows != 3 || gate.opened != 2 || gate.ended != 2 {
		t.Fatalf("rows %d, gate opened %d ended %d", rows, gate.opened, gate.ended)
	}
}
