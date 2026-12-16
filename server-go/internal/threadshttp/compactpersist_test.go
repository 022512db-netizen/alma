package threadshttp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestCompactPersist: the marks' updateMessageMetadata merges and the
// indicator's addMessage commit together; anything Go would not write as
// Node does (and an indicator that exists) writes nothing at all.
func TestCompactPersist(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":["t--u1","t--a1"]}`)
	message(t, db, "t--u1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "t--a1", "t", "", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"u1","role":"user","parts":[{"type":"text","text":"q"}]}', metadata = '{"usage":{"inputTokens":3},"x":1}' WHERE id = 't--u1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"a1","role":"assistant","parts":[]}', metadata = '{"isCompacted":false}' WHERE id = 't--a1'`)
	serve := func(body string) string {
		rec := httptest.NewRecorder()
		svc.ServeCompactPersist(rec, httptest.NewRequest("POST", CompactPersistPath, strings.NewReader(body)))
		return rec.Body.String()
	}
	body := func(marks, indicatorID string) string {
		return `{"threadId":"t","marks":` + marks + `,"indicator":{"threadId":"t","role":"assistant","appendToActivePath":true,"userParticipation":false,` +
			`"row":{"id":"t--` + indicatorID + `","message":"{\"id\":\"` + indicatorID + `\",\"role\":\"assistant\",\"parts\":[]}","metadata":"{\"isCompactionIndicator\":true}","parentId":null,"slotId":"t--` + indicatorID + `","depth":0,"parentToolCallId":null}}}`
	}
	marks := `[{"id":"t--u1","patch":{"isCompacted":true}},{"id":"t--a1","patch":{"compactedPartsBefore":2}},{"id":"t--gone","patch":{"isCompacted":true}}]`
	meta := func(id string) string {
		var m string
		_ = db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = ?`, id).Scan(&m)
		return m
	}
	path := func() string {
		var m string
		_ = db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&m)
		return m
	}

	// Nothing written for what Node must write.
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, slot_id, message, metadata, timestamp, created_at, updated_at) VALUES ('t--dup', 't', 't--dup', '{"role":"assistant"}', '{}', 'x', 'x', 'x')`)
	for name, b := range map[string]string{
		"indicator exists": body(marks, "dup"),
		"usage patch":      body(`[{"id":"t--u1","patch":{"usage":{"inputTokens":1}}}]`, "c1"),
		"surrogate":        strings.Replace(body(marks, "c1"), `"isCompacted":true`, `"isCompacted":"\ud800"`, 1),
		"other thread":     strings.Replace(body(marks, "c1"), `"indicator":{"threadId":"t"`, `"indicator":{"threadId":"u"`, 1),
	} {
		if got := serve(b); !strings.HasPrefix(got, `{"fallback":`) {
			t.Errorf("%s: %s", name, got)
		}
		if meta("t--u1") != `{"usage":{"inputTokens":3},"x":1}` || meta("t--a1") != `{"isCompacted":false}` || path() != `{"activePath":["t--u1","t--a1"]}` {
			t.Fatalf("%s wrote: %s %s %s", name, meta("t--u1"), meta("t--a1"), path())
		}
	}
	exec(t, db, `UPDATE chat_messages SET metadata = '"s"' WHERE id = 't--a1'`)
	if got := serve(body(marks, "c1")); !strings.HasPrefix(got, `{"fallback":`) || meta("t--u1") != `{"usage":{"inputTokens":3},"x":1}` {
		t.Fatalf("string metadata: %s %s", got, meta("t--u1"))
	}
	exec(t, db, `UPDATE chat_messages SET metadata = '{"isCompacted":false}' WHERE id = 't--a1'`)

	// One transaction: the merges ({...cur, ...patch}), the indicator, the path.
	if got := serve(body(marks, "c1")); got != `{"result":{"timeClues":["t--u1"]}}` {
		t.Fatalf("persist: %s", got)
	}
	if got := meta("t--u1"); got != `{"usage":{"inputTokens":3},"x":1,"isCompacted":true}` {
		t.Errorf("u1: %s", got)
	}
	if got := meta("t--a1"); got != `{"isCompacted":false,"compactedPartsBefore":2}` {
		t.Errorf("a1: %s", got)
	}
	if got := meta("t--c1"); got != `{"isCompactionIndicator":true}` {
		t.Errorf("indicator: %s", got)
	}
	if got := path(); !strings.Contains(got, `"activePath":["t--u1","t--a1","t--c1"]`) {
		t.Errorf("path: %s", got)
	}
}

func TestCompactPersistChildEnv(t *testing.T) {
	has := func(env []string) string {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, CompactPersistEnv+"="); ok {
				return v
			}
		}
		return ""
	}
	if got := has(CompactPersistChildEnv([]string{CompactPersistEnv + "=stale"}, "http://x/")); got != "http://x"+CompactPersistPath {
		t.Fatalf("url %q", got)
	}
	t.Setenv("ALMA_NODE_COMPACT_PERSIST", "1")
	if has(CompactPersistChildEnv([]string{CompactPersistEnv + "=stale"}, "http://x")) != "" {
		t.Fatal("kill switch kept the url")
	}
	t.Setenv("ALMA_NODE_COMPACT_PERSIST", "")
	t.Setenv("ALMA_NODE_COMPACT", "1")
	if has(CompactPersistChildEnv(nil, "http://x")) != "" {
		t.Fatal("ALMA_NODE_COMPACT kept the url")
	}
}

// TestPersistCompactionBodyMidTurnLiveBubble verifies PersistCompactionBody
// atomically marks earlier rows and appends a mid-turn indicator carrying
// liveTurnMessageId, and PresendRows surfaces both for the next turn.
func TestPersistCompactionBodyMidTurnLiveBubble(t *testing.T) {
	db, _, _ := setupB26(t)
	ctx := context.Background()
	thread(t, db, "t", "T", `{"activePath":["t--u1","t--a1","t--u2","t--live"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"2026-01-01T00:00:01.000Z","lastUserMessageAt":"2026-01-01T00:00:03.000Z","coverage":"active-path"}}`)
	message(t, db, "t--u1", "t", "t--u1", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "t--a1", "t", "t--a1", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	message(t, db, "t--u2", "t", "t--u2", "2026-01-01T00:00:03.000Z", "2026-01-01T00:00:03.000Z")
	message(t, db, "t--live", "t", "t--live", "2026-01-01T00:00:04.000Z", "2026-01-01T00:00:04.000Z")
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"u1","role":"user","parts":[{"type":"text","text":"q1"}]}', metadata = '{}' WHERE id = 't--u1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"a1","role":"assistant","parts":[{"type":"text","text":"r1"}]}', metadata = '{}' WHERE id = 't--a1'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"u2","role":"user","parts":[{"type":"text","text":"q2"}]}', metadata = '{}' WHERE id = 't--u2'`)
	exec(t, db, `UPDATE chat_messages SET message = '{"id":"live","role":"assistant","parts":[{"type":"text","text":"r2"}]}', metadata = '{"usage":{"inputTokens":16000}}' WHERE id = 't--live'`)

	raw := `{"threadId":"t","marks":[{"id":"t--u1","patch":{"isCompacted":true}},{"id":"t--a1","patch":{"isCompacted":true}}],` +
		`"indicator":{"threadId":"t","role":"assistant","appendToActivePath":true,"userParticipation":false,` +
		`"row":{"id":"t--compaction-1","message":"{\"id\":\"compaction-1\",\"role\":\"assistant\",\"parts\":[{\"type\":\"text\",\"text\":\"compacted\"}]}",` +
		`"metadata":"{\"isCompactionIndicator\":true,\"compactedMessageCount\":2,\"compactedMessageIds\":[\"t--u1\",\"t--a1\"],\"compactionSummary\":\"S\",\"originalTokens\":80000,\"compactedTokens\":16000,\"liveTurnMessageId\":\"t--live\"}",` +
		`"parentId":null,"slotId":"t--compaction-1","depth":0,"parentToolCallId":null}}}`

	clues, err := PersistCompactionBody(ctx, db, []byte(raw))
	if err != nil {
		t.Fatalf("PersistCompactionBody: %v", err)
	}
	if len(clues) != 1 || clues[0] != "t--u1" {
		t.Fatalf("clues = %v, want [t--u1]", clues)
	}
	rows, err := PresendRows(ctx, db, "t")
	if err != nil {
		t.Fatalf("PresendRows: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("PresendRows len = %d, want 5", len(rows))
	}
	if got := LatestUsageMessageIDFromPresendRows(rows); got != "t--live" {
		t.Fatalf("LatestUsageMessageIDFromPresendRows = %q, want t--live", got)
	}
}
