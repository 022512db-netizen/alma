package turns

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestUsageRecordOwed(t *testing.T) {
	ms := 1.0
	for _, c := range []struct {
		name string
		o    *nodebridge.TurnOutcome
		want bool
	}{
		{"no outcome", nil, false},
		{"no usage", &nodebridge.TurnOutcome{MessageStorageID: "m", FirstTokenAtMs: &ms}, false},
		{"null usage", &nodebridge.TurnOutcome{MessageStorageID: "m", TotalUsage: json.RawMessage("null"), FirstTokenAtMs: &ms}, false},
		{"no row id", &nodebridge.TurnOutcome{TotalUsage: json.RawMessage(`{"inputTokens":1}`)}, false},
		{"counts", &nodebridge.TurnOutcome{MessageStorageID: "m", TotalUsage: json.RawMessage(`{"inputTokens":1}`)}, true},
		{"cache write only", &nodebridge.TurnOutcome{MessageStorageID: "m", TotalUsage: json.RawMessage(`{"inputTokenDetails":{},"outputTokenDetails":{}}`), CacheWriteInputTokens: &ms}, true},
		{"times only", &nodebridge.TurnOutcome{MessageStorageID: "m", TotalUsage: json.RawMessage(`{}`), LastStreamAtMs: &ms}, true},
		{"nothing to report", &nodebridge.TurnOutcome{MessageStorageID: "m", TotalUsage: json.RawMessage(`{"inputTokenDetails":{},"outputTokenDetails":{}}`)}, false},
	} {
		if _, got := usageRecordOwed(c.o); got != c.want {
			t.Errorf("%s: owed = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWriteUsageRecord(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, timestamp TEXT)`,
		`CREATE TABLE usage_records (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, model TEXT, provider_id TEXT,
			date TEXT NOT NULL, input_tokens INTEGER DEFAULT 0, output_tokens INTEGER DEFAULT 0, cached_input_tokens INTEGER DEFAULT 0,
			cache_write_input_tokens INTEGER DEFAULT 0, reasoning_tokens INTEGER DEFAULT 0, total_tokens INTEGER DEFAULT 0,
			timestamp TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`INSERT INTO chat_messages VALUES ('t1--a', '2026-11-18T23:59:58.123Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	now := time.Date(2026, 11, 19, 1, 2, 3, 4_000_000, time.UTC)
	o := &nodebridge.TurnOutcome{MessageStorageID: "t1--a", TotalUsage: json.RawMessage(`{"inputTokens":120,"outputTokens":30,"inputTokenDetails":{"cacheReadTokens":40},"outputTokenDetails":{"reasoningTokens":7}}`)}
	u, _ := usageRecordOwed(o)
	if err := writeUsageRecord(ctx, db, "t1", "p1", "m1", o, u, now); err != nil {
		t.Fatal(err)
	}
	row := func(id string) string {
		var s string
		if err := db.QueryRow(`SELECT id||'|'||message_id||'|'||thread_id||'|'||ifnull(model,'null')||'|'||ifnull(provider_id,'null')||'|'||date||'|'||
			input_tokens||'|'||output_tokens||'|'||cached_input_tokens||'|'||cache_write_input_tokens||'|'||reasoning_tokens||'|'||total_tokens||'|'||
			timestamp||'|'||created_at||'|'||typeof(total_tokens) FROM usage_records WHERE message_id = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	want := "usage_t1--a|t1--a|t1|p1:m1|p1|2026-11-18|120|30|40|0|7|150|2026-11-18T23:59:58.123Z|2026-11-19T01:02:03.004Z|integer"
	if got := row("t1--a"); got != want {
		t.Fatalf("row = %s\nwant %s", got, want)
	}
	// A re-save updates the counts only.
	o.TotalUsage = json.RawMessage(`{"inputTokens":5,"totalTokens":9,"inputTokenDetails":{},"outputTokenDetails":{}}`)
	cw := 3.0
	o.CacheWriteInputTokens = &cw
	u, _ = usageRecordOwed(o)
	if err := writeUsageRecord(ctx, db, "t1", "p1", "m1", o, u, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	want = "usage_t1--a|t1--a|t1|p1:m1|p1|2026-11-18|5|0|0|3|0|9|2026-11-18T23:59:58.123Z|2026-11-19T01:02:03.004Z|integer"
	if got := row("t1--a"); got != want {
		t.Fatalf("re-save row = %s\nwant %s", got, want)
	}
	// No row: the date is now's; no model: model and provider null.
	o2 := &nodebridge.TurnOutcome{MessageStorageID: "t1--gone", TotalUsage: json.RawMessage(`{"outputTokens":2}`)}
	u, _ = usageRecordOwed(o2)
	if err := writeUsageRecord(ctx, db, "t1", "p1", "", o2, u, now); err != nil {
		t.Fatal(err)
	}
	want = "usage_t1--gone|t1--gone|t1|null|null|2026-11-19|0|2|0|0|0|2|2026-11-19T01:02:03.004Z|2026-11-19T01:02:03.004Z|integer"
	if got := row("t1--gone"); got != want {
		t.Fatalf("no-row record = %s\nwant %s", got, want)
	}
}

func TestUsageRecordKillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_USAGE_RECORD", "1")
	if usageRecordInGo() {
		t.Fatal("ALMA_NODE_USAGE_RECORD=1 must keep the usage record in Node")
	}
}
