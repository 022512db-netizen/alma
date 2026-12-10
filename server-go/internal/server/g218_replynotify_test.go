package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G218: a reply in the personal agent's main conversation is pushed from Go,
// and one restating the reply before it (repeatOf) is not, with Node idle.
func TestG218PersonalMainReplyNotify(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_MOBILE_PUSH_IGNORE_IDLE", "1")
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('main', 'Alma', '{"activePath":["u1","a1","a2"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"2026-03-01T10:00:00.000Z","lastUserMessageAt":"2026-03-01T10:00:00.000Z","coverage":"active-path"}}', '2026-03-01T10:00:00.000Z', '2026-03-01T10:00:00.000Z')`)
	row := func(id, parent, role, text, at string) {
		var p any
		if parent != "" {
			p = parent
		}
		exec(`INSERT INTO chat_messages (id, thread_id, parent_id, message, timestamp, metadata, created_at, updated_at) VALUES (?, 'main', ?, ?, ?, '{}', ?, ?)`,
			id, p, `{"id":"`+id+`","role":"`+role+`","parts":[{"type":"text","text":"`+text+`"}]}`, at, at, at)
	}
	row("u1", "", "user", "Book the 9:00 train", "2026-03-01T10:00:00.000Z")
	row("a1", "u1", "assistant", "Booked the 9:00 train.", "2026-03-01T10:00:10.000Z")
	row("a2", "a1", "assistant", "Booked the 9:00 train.", "2026-03-01T10:00:20.000Z")

	s, _, sent := pushServerOn(t, db)
	s.Registry = router.New("")
	var calls []string
	g38Personal(s, &calls)
	ctx := context.Background()
	writePersonalState(t, `{"settings":{"threadId":"main"}}`)
	s.personalAttachIdle(ctx)
	if a := s.Personal.Current(); a == nil || a.MainThreadID(ctx) != "main" {
		t.Fatal("not attached")
	}
	run := func(id string) error { return s.replyNotifyGo(ctx, db, "main", id, "") }
	if p, ok := s.personalActivePath(ctx, "main"); !ok || len(p) != 3 {
		t.Fatalf("active path: %v %d", ok, len(p))
	}

	if err := run("a1"); err != nil {
		t.Fatalf("a1: %v", err)
	}
	if len(*sent) != 1 || (*sent)[0] != "reply|Alma|Booked the 9:00 train." {
		t.Fatalf("a1 sent %v", *sent)
	}
	// a2 restates a1: hidden by the clients, nobody buzzed.
	if err := run("a2"); err != nil {
		t.Fatalf("a2: %v", err)
	}
	if len(*sent) != 1 {
		t.Fatalf("a2 (a repeat) sent %v", *sent)
	}
	if len(calls) != 0 {
		t.Fatalf("Node asked for %v", calls)
	}
	for _, k := range []string{"ALMA_NODE_PERSONAL_REPLY_NOTIFY", personalNoticesNodeKey} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if err := run("a1"); !errors.Is(err, errReplyNotifyNode) {
				t.Fatalf("kill switch: %v", err)
			}
		})
	}
}
