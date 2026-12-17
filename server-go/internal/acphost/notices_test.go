package acphost

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func noticeTestDB(t *testing.T) *sql.DB {
	t.Helper()
	return routetest.DB(t, `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT DEFAULT '{}');
CREATE TABLE chat_messages (
	id TEXT PRIMARY KEY,
	thread_id TEXT NOT NULL,
	message TEXT NOT NULL,
	metadata TEXT DEFAULT '{}',
	created_at TEXT NOT NULL
);`)
}

func insertNoticeMsg(t *testing.T, db *sql.DB, threadID, id, role, text, meta, ts string) {
	t.Helper()
	uiID := strings.TrimPrefix(id, threadID+"--")
	msg := `{"id":"` + uiID + `","role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]}`
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, metadata, created_at) VALUES (?, ?, ?, ?, ?)`, id, threadID, msg, meta, ts); err != nil {
		t.Fatal(err)
	}
}

func TestTrailingNoticesForACP(t *testing.T) {
	db := noticeTestDB(t)
	ctx := context.Background()

	// Thread 1: u1 -> a1 -> pn-1 -> pn-2 (dup skipped) -> pn-3 -> u2 -> u2b (folded steer)
	if _, err := db.Exec(`INSERT INTO chat_threads (id, metadata) VALUES ('t1', '{"activePath":["t1--u1","t1--a1","t1--pn-1","t1--pn-2","t1--pn-3","t1--u2","t1--u2b"]}')`); err != nil {
		t.Fatal(err)
	}
	insertNoticeMsg(t, db, "t1", "t1--u1", "user", "dispatch herdr", `{}`, "2026-12-17T01:00:00Z")
	insertNoticeMsg(t, db, "t1", "t1--a1", "assistant", "dispatched", `{}`, "2026-12-17T01:00:01Z")
	insertNoticeMsg(t, db, "t1", "t1--pn-1", "assistant", "Herdr job 1 done", `{"personal":{"kind":"herdr-done"}}`, "2026-12-17T01:01:00Z")
	insertNoticeMsg(t, db, "t1", "t1--pn-2", "assistant", "Herdr job 1 done dup", `{"personal":{"kind":"herdr-done"},"personalDuplicateOf":"t1--pn-1"}`, "2026-12-17T01:01:01Z")
	insertNoticeMsg(t, db, "t1", "t1--pn-3", "assistant", "Herdr job 2 done", `{"personal":{"kind":"herdr-done"}}`, "2026-12-17T01:02:00Z")
	insertNoticeMsg(t, db, "t1", "t1--u2", "user", "next step", `{}`, "2026-12-17T01:03:00Z")
	insertNoticeMsg(t, db, "t1", "t1--u2b", "user", "and check logs", `{}`, "2026-12-17T01:03:01Z")

	got := trailingNoticesForACP(ctx, db, "t1")
	if len(got) != 2 {
		t.Fatalf("got %d notices, want 2: %+v", len(got), got)
	}
	if got[0].ID != "t1--pn-1" || !strings.Contains(got[0].Text, "Herdr job 1 done") {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].ID != "t1--pn-3" || !strings.Contains(got[1].Text, "Herdr job 2 done") {
		t.Fatalf("got[1] = %+v", got[1])
	}

	// After Turn 2 replies normally (a2) and user sends u3: no trailing notices!
	insertNoticeMsg(t, db, "t1", "t1--a2", "assistant", "saw both reports", `{}`, "2026-12-17T01:04:00Z")
	insertNoticeMsg(t, db, "t1", "t1--u3", "user", "anything else", `{}`, "2026-12-17T01:05:00Z")
	if _, err := db.Exec(`UPDATE chat_threads SET metadata = '{"activePath":["t1--u1","t1--a1","t1--pn-1","t1--pn-3","t1--u2","t1--a2","t1--u3"]}' WHERE id = 't1'`); err != nil {
		t.Fatal(err)
	}
	if got := trailingNoticesForACP(ctx, db, "t1"); len(got) != 0 {
		t.Fatalf("after normal assistant reply, expected 0 notices, got %+v", got)
	}

	// Mixed ordering: [a1, threadNotice(noContext), threadNotice, pn-1, threadNoticeAfter, u2]
	// threadNotice before pn-1 IS included (pn-1 broke Go's trailing-user slice);
	// threadNoticeAfter sits strictly after pn-1 (already in Go's trailing-user slice) so omitted!
	if _, err := db.Exec(`INSERT INTO chat_threads (id, metadata) VALUES ('t2', '{"activePath":["t2--a1","t2--tn0","t2--tn1","t2--pn-1","t2--tn2","t2--u2"]}')`); err != nil {
		t.Fatal(err)
	}
	insertNoticeMsg(t, db, "t2", "t2--a1", "assistant", "hi", `{}`, "2026-12-17T02:00:00Z")
	insertNoticeMsg(t, db, "t2", "t2--tn0", "assistant", "hidden", `{"threadNotice":true,"noContext":true}`, "2026-12-17T02:00:10Z")
	insertNoticeMsg(t, db, "t2", "t2--tn1", "assistant", "deploy alert", `{"threadNotice":true}`, "2026-12-17T02:00:20Z")
	insertNoticeMsg(t, db, "t2", "t2--pn-1", "assistant", "herdr finished", `{"personal":{"kind":"herdr-done"}}`, "2026-12-17T02:00:30Z")
	insertNoticeMsg(t, db, "t2", "t2--tn2", "assistant", "trailing notify", `{"threadNotice":true}`, "2026-12-17T02:00:40Z")
	insertNoticeMsg(t, db, "t2", "t2--u2", "user", "status?", `{}`, "2026-12-17T02:00:50Z")

	got2 := trailingNoticesForACP(ctx, db, "t2")
	if len(got2) != 2 || got2[0].ID != "t2--tn1" || got2[1].ID != "t2--pn-1" {
		t.Fatalf("mixed notices = %+v, want [t2--tn1, t2--pn-1]", got2)
	}

	// Only threadNotice right before u2 -> Go ConvertMessagesToACP already includes it.
	if _, err := db.Exec(`INSERT INTO chat_threads (id, metadata) VALUES ('t3', '{"activePath":["t3--a1","t3--tn1","t3--u2"]}')`); err != nil {
		t.Fatal(err)
	}
	insertNoticeMsg(t, db, "t3", "t3--a1", "assistant", "hi", `{}`, "2026-12-17T03:00:00Z")
	insertNoticeMsg(t, db, "t3", "t3--tn1", "assistant", "notify only", `{"threadNotice":true}`, "2026-12-17T03:00:10Z")
	insertNoticeMsg(t, db, "t3", "t3--u2", "user", "ok", `{}`, "2026-12-17T03:00:20Z")
	if got3 := trailingNoticesForACP(ctx, db, "t3"); len(got3) != 0 {
		t.Fatalf("trailing threadNotice only should be empty in Go, got %+v", got3)
	}
}
