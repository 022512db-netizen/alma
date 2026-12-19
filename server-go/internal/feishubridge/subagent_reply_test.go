package feishubridge

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const subagentTestSchema = g405Schema + `
CREATE TABLE channel_mappings (
	id TEXT PRIMARY KEY,
	platform TEXT NOT NULL,
	external_chat_id TEXT NOT NULL,
	external_user_id TEXT NOT NULL,
	thread_id TEXT NOT NULL,
	is_active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	attached INTEGER NOT NULL DEFAULT 0
);`

func waitFeishuCalls(t *testing.T, f *fakeRT, want int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		n := len(f.calls)
		f.mu.Unlock()
		if n >= want {
			return f.take()
		}
		time.Sleep(5 * time.Millisecond)
	}
	return f.take()
}

// Reproduces the Feishu subagent reply mixup (Discord: smithereens): a parent
// assistant row keeps its earlier timestamp while Researcher subagent rows get
// newer timestamps. Completion must send the main assistant's top-level reply.
func TestFeishuSubagentReplyIsolation(t *testing.T) {
	f := &fakeRT{}
	b := newTestBot(t, f)
	db := routetest.DB(t, subagentTestSchema)
	b.s.cfg.DB = func() *sql.DB { return db }

	mainMsg := `{"id":"a1","role":"assistant","parts":[` +
		`{"type":"text","text":"我会把实际退款动作和订单详情文案分开核对。"},` +
		`{"type":"tool-Task","toolCallId":"tc_sub_1"},` +
		`{"type":"text","text":"子代理嵌套文本","parentToolCallId":"tc_sub_1"},` +
		`{"type":"text","text":"有，代码能确认的一类是青春 App / 连锁小程序先支付成功，再异步补建门店收银单。"}` +
		`]}`
	subMsg := `{"id":"sub1","role":"assistant","parts":[{"type":"text","text":"Researcher 内部调研结果：不应直接发给用户"}]}`
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, parent_tool_call_id, message, timestamp, created_at, updated_at) VALUES
		('u1', 't1', NULL, '{"id":"u1","role":"user","parts":[{"type":"text","text":"核对退款路径"}]}', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z'),
		('a1', 't1', NULL, ?, '2026-12-15T10:00:01.000Z', '2026-12-15T10:00:01.000Z', '2026-12-15T10:14:19.000Z'),
		('sub1', 't1', 'tc_sub_1', ?, '2026-12-15T10:08:00.000Z', '2026-12-15T10:08:00.000Z', '2026-12-15T10:08:00.000Z')`, mainMsg, subMsg); err != nil {
		t.Fatal(err)
	}

	b.mu.Lock()
	b.gens["t1"] = &gen{channelID: "oc_1", threadID: "t1"}
	b.mu.Unlock()
	b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"t1","assistantMessageId":"a1"}}`))

	calls := waitFeishuCalls(t, f, 1)
	joined := strings.Join(calls, "\n")
	if !strings.Contains(joined, "有，代码能确认的一类是青春 App") {
		t.Fatalf("main reply not delivered: %v", calls)
	}
	if strings.Contains(joined, "Researcher 内部调研结果") || strings.Contains(joined, "子代理嵌套文本") {
		t.Fatalf("subagent text leaked into Feishu reply: %v", calls)
	}
}

func TestFeishuPerMessageDedupAllowsFollowup(t *testing.T) {
	f := &fakeRT{}
	b := newTestBot(t, f)
	db := routetest.DB(t, subagentTestSchema)
	b.s.cfg.DB = func() *sql.DB { return db }
	if _, err := db.Exec(`INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at)
		VALUES ('m1', 'feishu', 'oc_1', 'ou_1', 't1', 1, '2026-12-15T10:00:00.000Z', '2026-12-15T10:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES
		('a1', 't1', '{"id":"a1","role":"assistant","parts":[{"type":"text","text":"First reply"}]}', '2026-12-15T10:00:01.000Z', '2026-12-15T10:00:01.000Z', '2026-12-15T10:00:01.000Z'),
		('a2', 't1', '{"id":"a2","role":"assistant","parts":[{"type":"text","text":"Background follow-up"}]}', '2026-12-15T10:00:10.000Z', '2026-12-15T10:00:10.000Z', '2026-12-15T10:00:10.000Z')`); err != nil {
		t.Fatal(err)
	}

	b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"t1","assistantMessageId":"a1"}}`))
	calls1 := waitFeishuCalls(t, f, 1)
	if !strings.Contains(strings.Join(calls1, "\n"), "First reply") {
		t.Fatalf("first reply missing: %v", calls1)
	}
	// Duplicate a1 must be dropped; distinct a2 must be delivered.
	b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"t1","assistantMessageId":"a1"}}`))
	b.handleWsMessage(parseObj(t, `{"type":"generation_completed","data":{"threadId":"t1","assistantMessageId":"a2"}}`))
	calls2 := waitFeishuCalls(t, f, 1)
	joined := strings.Join(calls2, "\n")
	if !strings.Contains(joined, "Background follow-up") || strings.Contains(joined, "First reply") {
		t.Fatalf("expected only a2 follow-up: %v", calls2)
	}
}

func TestFeishuSubagentKeepaliveAndFrameFilter(t *testing.T) {
	f := &fakeRT{}
	b := newTestBot(t, f)
	g := &gen{channelID: "oc_1", threadID: "t1", lastActivity: 1000, stopWatchdog: func() {}}
	b.mu.Lock()
	b.gens["t1"] = g
	b.mu.Unlock()

	b.handleWsMessage(parseObj(t, `{"type":"subagent_message_delta","data":{"context":{"threadId":"t1","parentToolCallId":"tc_1"},"deltas":[]}}`))
	b.handleWsMessage(parseObj(t, `{"type":"message_added","data":{"id":"sub1","threadId":"t1","parentToolCallId":"tc_1","message":{"id":"sub1","role":"assistant","parts":[{"type":"text","text":"Subagent row"}]}}}`))
	b.handleWsMessage(parseObj(t, `{"type":"message_delta","data":{"threadId":"t1","messageId":"a1","deltas":[{"type":"part_add","part":{"type":"text","text":"Nested","parentToolCallId":"tc_1"}}]}}`))

	b.mu.Lock()
	defer b.mu.Unlock()
	if g.lastActivity <= 1000 {
		t.Fatalf("lastActivity not refreshed: %d", g.lastActivity)
	}
	if g.accumulatedText != "" {
		t.Fatalf("subagent text entered accumulatedText: %q", g.accumulatedText)
	}
}
