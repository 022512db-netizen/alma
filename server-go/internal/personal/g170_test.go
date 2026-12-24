package personal

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// TestG170RecentThreads: recentThreads() read from the database as Node's
// lambda does, and Node asked where Go is unsure.
func TestG170RecentThreads(t *testing.T) {
	t.Setenv(ThreadReadsEnv, "")
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, metadata TEXT, prompt_app_id TEXT,
			is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER, updated_at TEXT NOT NULL)`,
		`CREATE TABLE channel_mappings (thread_id TEXT, is_active INTEGER, attached INTEGER NOT NULL DEFAULT 0)`,
		`INSERT INTO channel_mappings (thread_id, is_active) VALUES ('chan', 1), ('oldchan', 0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, title string, meta any, app any, fav int, at string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO chat_threads (id, title, metadata, prompt_app_id, is_favorited, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, title, meta, app, fav, at); err != nil {
			t.Fatal(err)
		}
	}
	stamp := func(min int) string { return fmt.Sprintf("2026-03-01T10:%02d:00.000Z", min) }
	add("old", "Old", `{}`, nil, 0, stamp(1))
	add("fav", "", `{"activePath":["x"]}`, nil, 1, stamp(2))
	add("cron", "Cron", `{"isCron":true}`, nil, 0, stamp(50))
	add("run", "Run", `{"personalRun":{"id":"r"}}`, nil, 0, stamp(51))
	add("lane", "Room lane", `{"botLane":{"botId":"alma","roomThreadId":"r"}}`, nil, 1, stamp(54))
	add("chan", "Chan", nil, nil, 0, stamp(52))
	add("oldchan", "Was a channel", `null`, nil, 0, stamp(40))
	add("app", "App", `{}`, "p1", 0, stamp(53))
	add("falsy", "Falsy flags", `{"isCron":false,"personalRun":0}`, nil, 0, stamp(30))
	add("str", "String meta", `"x"`, nil, 0, stamp(20))
	for i := 0; i < 10; i++ {
		add(fmt.Sprintf("n%d", i), fmt.Sprintf("N%d", i), `{}`, nil, 0, stamp(3+i))
	}
	var asked int
	h := &NodeHost{
		DB: func() *sql.DB { return db },
		Call: func(context.Context, any, bool) (any, error) {
			asked++
			o := jsonx.NewObject()
			o.Set("id", "node")
			o.Set("title", "Node")
			return []any{o}, nil
		},
	}
	ctx := context.Background()
	got := h.RecentThreads(ctx)
	want := []string{"oldchan:Was a channel", "falsy:Falsy flags", "str:String meta", "n9:N9", "n8:N8", "n7:N7", "n6:N6", "n5:N5", "n4:N4", "n3:N3", "n2:N2", "n1:N1"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, c := range got {
		if c.ID+":"+c.Title != want[i] {
			t.Errorf("%d: %s:%s, want %s", i, c.ID, c.Title, want[i])
		}
	}
	if asked != 0 {
		t.Fatalf("Node asked %d times", asked)
	}
	// Fewer rows: an empty title is Untitled, and the favorite falls back
	// to its place by time.
	if _, err := db.Exec(`DELETE FROM chat_threads WHERE id LIKE 'n%' OR id IN ('oldchan', 'falsy', 'str')`); err != nil {
		t.Fatal(err)
	}
	got = h.RecentThreads(ctx)
	if len(got) != 2 || got[0] != (TriageCandidate{"fav", "Untitled"}) || got[1] != (TriageCandidate{"old", "Old"}) {
		t.Fatalf("short list: %v", got)
	}
	for _, bad := range []string{
		`INSERT INTO chat_threads (id, title, metadata, updated_at) VALUES ('b', 'B', '{', '` + stamp(5) + `')`,
		`INSERT INTO chat_threads (id, title, metadata, updated_at) VALUES ('b', 'B', '{}', '2026-03-01 10:05:00')`,
	} {
		if _, err := db.Exec(bad); err != nil {
			t.Fatal(err)
		}
		before := asked
		if got := h.RecentThreads(ctx); asked != before+1 || len(got) != 1 || got[0].ID != "node" {
			t.Errorf("%s: want Node, got %v", bad, got)
		}
		if _, err := db.Exec(`DELETE FROM chat_threads WHERE id = 'b'`); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(ThreadReadsEnv, "1")
	before := asked
	h.RecentThreads(ctx)
	if asked != before+1 {
		t.Error("kill switch: want Node")
	}
}
