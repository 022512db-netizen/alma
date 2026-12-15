package discordbridge

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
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

func TestDiscordSubagentReplyIsolationAndKeepalive(t *testing.T) {
	f := &fakeRT{}
	db := routetest.DB(t, subagentTestSchema)
	b := newTestBot(t, f, Config{DB: func() *sql.DB { return db }})

	mainMsg := `{"id":"a1","role":"assistant","parts":[` +
		`{"type":"tool-Task","toolCallId":"tc_1"},` +
		`{"type":"text","text":"Nested subagent text","parentToolCallId":"tc_1"},` +
		`{"type":"tool-AttemptCompletion","parentToolCallId":"tc_1","output":{"result":"Nested completion"}},` +
		`{"type":"text","text":"Main Discord reply."}` +
		`]}`
	subMsg := `{"id":"sub1","role":"assistant","parts":[{"type":"text","text":"Subagent row reply"}]}`
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES
		('u1', 't1', NULL, '{"id":"u1","role":"user","parts":[{"type":"text","text":"hi"}]}', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z'),
		('a1', 't1', NULL, ?, '2026-12-15T10:00:01.000Z', '2026-12-15T10:00:01.000Z', '2026-12-15T10:05:00.000Z'),
		('sub1', 't1', 'tc_1', ?, '2026-12-15T10:03:00.000Z', '2026-12-15T10:03:00.000Z', '2026-12-15T10:03:00.000Z')`, mainMsg, subMsg); err != nil {
		t.Fatal(err)
	}

	g := &gen{channelID: "c1", threadID: "t1", hadToolCalls: true, lastActivity: 1000, stopWatchdog: func() {}}
	b.mu.Lock()
	b.gens["t1"] = g
	b.mu.Unlock()

	b.handleWsMessage(parseObj(t, `{"type":"subagent_message_delta","data":{"context":{"threadId":"t1","parentToolCallId":"tc_1"},"deltas":[]}}`))
	b.mu.Lock()
	refreshed := g.lastActivity
	b.mu.Unlock()
	if refreshed <= 1000 {
		t.Fatalf("subagent_message_delta did not refresh lastActivity: %d", refreshed)
	}

	b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"t1","assistantMessageId":"a1"}}`))
	deadline := time.Now().Add(2 * time.Second)
	var sentText string
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for i, c := range f.calls {
			if c == "send" && i < len(f.args) {
				sentText = jsonx.MarshalString(f.args[i])
			}
		}
		f.mu.Unlock()
		if sentText != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(sentText, "Main Discord reply.") {
		t.Fatalf("main Discord reply not sent: %q", sentText)
	}
	if strings.Contains(sentText, "Subagent row reply") || strings.Contains(sentText, "Nested subagent text") || strings.Contains(sentText, "Nested completion") {
		t.Fatalf("subagent text leaked into Discord reply: %q", sentText)
	}
}
