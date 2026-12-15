package weixinbridge

import (
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const subagentTestSchema = `CREATE TABLE chat_messages (
	id TEXT PRIMARY KEY NOT NULL,
	thread_id TEXT NOT NULL,
	parent_id TEXT,
	slot_id TEXT,
	depth INTEGER NOT NULL DEFAULT 0,
	parent_tool_call_id TEXT,
	message TEXT NOT NULL,
	timestamp TEXT NOT NULL,
	metadata TEXT DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`

func TestWeixinSubagentIsolation(t *testing.T) {
	if _, _, ok := backgroundPost(parseObj(t, `{"id":"sub1","parentToolCallId":"tc_1","message":{"role":"assistant","parts":[{"type":"text","text":"sub"}]}}`)); ok {
		t.Fatal("backgroundPost accepted a subagent row")
	}

	g := &gen{}
	addFrameText(g, parseObj(t, `{"id":"sub1","parentToolCallId":"tc_1","message":{"role":"assistant","parts":[{"type":"text","text":"sub"}]}}`))
	addFrameText(g, parseObj(t, `{"id":"a1","message":{"role":"assistant","parts":[{"type":"text","text":"Main "},{"type":"text","text":"nested","parentToolCallId":"tc_1"}]}}`))
	if got := deltaText(parseObj(t, `{"type":"part_add","part":{"type":"text","text":"nested","parentToolCallId":"tc_1"}}`)); got != "" {
		t.Fatalf("nested part_add delta not ignored: %q", got)
	}
	if g.accumulatedText != "Main " {
		t.Fatalf("accumulatedText = %q, want %q", g.accumulatedText, "Main ")
	}

	db := routetest.DB(t, subagentTestSchema)
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES
		('a1', 't1', NULL, '{"id":"a1","role":"assistant","parts":[{"type":"text","text":"Main"}]}', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z'),
		('sub1', 't1', 'tc_1', '{"id":"sub1","role":"assistant","parts":[{"type":"text","text":"Sub"}]}', '2026-12-15T10:01:00.000Z', '2026-12-15T10:01:00.000Z', '2026-12-15T10:01:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	s := New(Config{DB: func() *sql.DB { return db }, Logf: t.Logf})
	t.Cleanup(s.Close)
	b := newBot(s, "b1")
	t.Cleanup(b.cancel)
	rows, err := b.threadMessages("t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].id != "a1" {
		t.Fatalf("threadMessages returned subagent rows: %+v", rows)
	}

	active := &gen{threadID: "t1", lastActivity: 1000, stopWatchdog: func() {}}
	b.mu.Lock()
	b.gens["t1"] = active
	b.mu.Unlock()
	b.handleWsMessage(parseObj(t, `{"type":"subagent_message_delta","data":{"context":{"threadId":"t1","parentToolCallId":"tc_1"},"deltas":[]}}`))
	b.mu.Lock()
	refreshed := active.lastActivity
	b.mu.Unlock()
	if refreshed <= 1000 {
		t.Fatalf("subagent_message_delta did not refresh lastActivity: %d", refreshed)
	}
}
