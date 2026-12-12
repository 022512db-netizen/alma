package bridgeidle

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`

func TestG405Hold(t *testing.T) {
	running := func(string) bool { return true }
	idle := func(string) bool { return false }
	if !Hold(running, "t1", 6*60*1000) {
		t.Fatal("a running turn was not waited for")
	}
	if Hold(idle, "t1", 6*60*1000) || Hold(nil, "t1", 6*60*1000) {
		t.Fatal("waited on a turn that is not running")
	}
	if Hold(running, "t1", HoldCapMS) {
		t.Fatal("waited past the cap")
	}
	t.Setenv("ALMA_NODE_BRIDGE_IDLE_RESEND", "1")
	if Hold(running, "t1", 6*60*1000) {
		t.Fatal("kill switch: still waited")
	}
}

func TestG405TurnReply(t *testing.T) {
	db := routetest.DB(t, schema)
	add := func(id, role, text, ts string) {
		t.Helper()
		msg := `{"id":"` + id + `","role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]}`
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, 't1', ?, ?, ?, ?)`, id, msg, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	add("u1", "user", "first", "2026-12-12T01:00:00.000Z")
	add("a1", "assistant", "Old answer", "2026-12-12T01:00:01.000Z")
	add("u2", "user", "second", "2026-12-12T01:05:00.000Z")
	msg, stale, err := TurnReply(db, "t1")
	if err != nil || !stale || msg != nil {
		t.Fatalf("earlier turn's reply: msg %v stale %v err %v", msg, stale, err)
	}
	t.Setenv("ALMA_NODE_BRIDGE_IDLE_RESEND", "1")
	if msg, stale, _ := TurnReply(db, "t1"); stale || msg == nil || msg.Val("id") != "a1" {
		t.Fatalf("kill switch: msg %v stale %v", msg, stale)
	}
	t.Setenv("ALMA_NODE_BRIDGE_IDLE_RESEND", "")
	add("a2", "assistant", "New answer", "2026-12-12T01:05:02.000Z")
	if msg, stale, _ := TurnReply(db, "t1"); stale || msg == nil || msg.Val("id") != "a2" {
		t.Fatalf("this turn's reply: msg %v stale %v", msg, stale)
	}
	if msg, stale, err := TurnReply(db, "t-none"); msg != nil || stale || err != nil {
		t.Fatalf("empty thread: msg %v stale %v err %v", msg, stale, err)
	}
}
