package toolgen

import (
	"context"
	"testing"
)

func TestChatModel(t *testing.T) {
	s, db := newService(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, model TEXT, updated_at TEXT, is_incognito INTEGER)`)
	exec(`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, metadata TEXT)`)
	add(t, db, "p1", "custom", "k", "http://127.0.0.1:1/v1", nil, "")
	add(t, db, "off", "custom", "k", "http://127.0.0.1:1/v1", nil, "enabled = 0")
	add(t, db, "agent", "acp", "", "claude", nil, "")
	exec(`INSERT INTO chat_threads VALUES ('t1', 'p1:thread', '2026-01-01', 0), ('t2', 'agent:x', '2026-01-04', 0),
		('t3', 'off:x', '2026-01-03', 0), ('t4', 'p1:secret', '2026-01-05', 1), ('t5', NULL, '2026-01-06', 0)`)
	exec(`INSERT INTO chat_messages VALUES ('a1', '{"model":"p1:message"}'), ('a2', '{"model":"gone:x"}'), ('a3', NULL), ('a4', 'not json')`)
	check := func(thread, message, want string) {
		t.Helper()
		pid, mid, ok := s.ChatModel(context.Background(), thread, message)
		got := ""
		if ok {
			got = pid + ":" + mid
		}
		if got != want {
			t.Errorf("ChatModel(%q, %q) = %q, want %q", thread, message, got, want)
		}
	}
	check("t1", "a1", "p1:message")
	check("t1", "a2", "p1:thread")
	check("t1", "a3", "p1:thread")
	check("t1", "a4", "p1:thread")
	check("t1", "", "p1:thread")
	// An agent, a provider switched off, no model: not another chat's.
	check("t2", "", "")
	check("t3", "a2", "")
	check("t5", "", "")
	// No chat named: the last used that can be asked, never a private one.
	check("", "", "p1:thread")
	exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', '{"chat":{"defaultModel":"p1:default"}}')`)
	check("t1", "", "p1:thread")
	check("t2", "", "p1:default")
	check("", "", "p1:default")
}
