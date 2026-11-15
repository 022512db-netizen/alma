package threadshttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// The read paths the desktop hits most, on a realistic database: 600
// threads of 30 messages and one of 400 (~1 KB of text each), indexed as
// electron/database-sqlite.ts indexes them.
func benchSetup(b *testing.B) *router.Registry {
	b.Helper()
	db, err := store.Open(filepath.Join(b.TempDir(), store.DBFile))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { db.Close() })
	if _, err := db.Exec(schema + `; CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content);
		CREATE INDEX idx_messages_thread_id ON chat_messages(thread_id);
		CREATE INDEX idx_messages_timestamp ON chat_messages(timestamp);
		CREATE INDEX idx_messages_version_info ON chat_messages(thread_id, timestamp, id, slot_id, created_at);
		CREATE INDEX idx_messages_parent_id ON chat_messages(parent_id);
		CREATE INDEX idx_messages_slot_id ON chat_messages(slot_id);
		CREATE INDEX idx_messages_depth ON chat_messages(depth);
		CREATE INDEX idx_threads_updated_at ON chat_threads(updated_at)`); err != nil {
		b.Fatal(err)
	}
	text := strings.Repeat("kubernetes rollout latency cache index migration sqlite websocket renderer streaming ", 12)
	tx, _ := db.Begin()
	add := func(tid string, n int) {
		ids := make([]string, n)
		for i := range n {
			ids[i] = fmt.Sprintf("%s-m%d", tid, i)
		}
		meta, _ := json.Marshal(map[string]any{"activePath": ids, "_activePathRebuilt": true})
		if _, err := tx.Exec(`INSERT INTO chat_threads (id, title, model, metadata, created_at, updated_at) VALUES (?,?,?,?,?,?)`, tid, "Thread "+tid, "bench:model", string(meta), ts, ts); err != nil {
			b.Fatal(err)
		}
		parent := any(nil)
		for i := range n {
			id := ids[i]
			role := "user"
			if i%2 == 1 {
				role = "assistant"
			}
			msg, _ := json.Marshal(map[string]any{"id": id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
			if _, err := tx.Exec(`INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, metadata, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
				id, tid, parent, id, i, string(msg), ts, "{}", ts, ts); err != nil {
				b.Fatal(err)
			}
			if _, err := tx.Exec(`INSERT INTO messages_fts (message_id, thread_id, content) VALUES (?,?,?)`, id, tid, text); err != nil {
				b.Fatal(err)
			}
			parent = id
		}
	}
	for i := range 600 {
		add(fmt.Sprintf("t%04d", i), 30)
	}
	add("big", 400)
	// The stored chronology a settled thread has (else the read refreshes it).
	rows, err := messagesTable.All(tx, `WHERE "thread_id" = 'big' ORDER BY "depth"`)
	if err != nil {
		b.Fatal(err)
	}
	chron, err := chronology(rows)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE chat_threads SET metadata = json_set(metadata, '$.chronology', json(?)) WHERE id = 'big'`, string(jsonx.Marshal(chron))); err != nil {
		b.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }, ThreadSync: func(context.Context, string, any) error { return nil }})
	return reg
}

func benchGet(b *testing.B, reg *router.Registry, target string) {
	req := httptest.NewRequest("GET", target, nil)
	rt := reg.Lookup(req)
	if rt == nil {
		b.Fatalf("no route %s", target)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w := httptest.NewRecorder()
		if err := rt.Handler(w, httptest.NewRequest("GET", target, nil), nil, false); err != nil {
			if err == httpx.ErrDefer {
				b.Fatalf("%s deferred to Node", target)
			}
			b.Fatal(err)
		}
		if w.Code != 200 {
			b.Fatalf("%s: %d", target, w.Code)
		}
	}
}

func BenchmarkPerfThreadsList(b *testing.B) { benchGet(b, benchSetup(b), "/api/threads") }
func BenchmarkPerfThread(b *testing.B)      { benchGet(b, benchSetup(b), "/api/threads/big") }
func BenchmarkPerfMessages(b *testing.B)    { benchGet(b, benchSetup(b), "/api/threads/big/messages") }
func BenchmarkPerfSearch(b *testing.B) {
	benchGet(b, benchSetup(b), "/api/search/threads?q=kubernetes")
}
