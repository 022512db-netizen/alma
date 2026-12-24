package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/startup"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/threads"
)

// A quit ends the running turns, and one that ends on the way out says so in
// the database. The next start still has to find it cut off, however long it
// had been running, and must leave alone what was not running.
func TestQuitLeavesRunningTurnsForTheNextStart(t *testing.T) {
	db := routetest.DB(t, g49Schema)
	var path string
	if err := db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-5 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	for _, th := range []struct {
		id  string
		gen int
	}{{"acp", 1}, {"long", 1}, {"stopped", 0}} {
		if _, err := db.Exec(`INSERT INTO chat_threads (id, title, model, is_generating, created_at, updated_at) VALUES (?, ?, 'p:m', ?, 'x', ?)`,
			th.id, th.id, th.gen, old); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, 'x', 'x')`,
			th.id+"-u", th.id, `{"id":"u","role":"user","parts":[{"type":"text","text":"go"}]}`, old); err != nil {
			t.Fatal(err)
		}
	}
	gen := &genreg.Registry{}
	gen.NodeSet("acp")
	gen.NodeSet("long")
	ths := &threads.Service{}
	ths.EnableControls(&threads.Controls{Gen: gen})
	s := &Server{db: db, Threads: ths}
	s.cfg.DataDir = filepath.Dir(path)

	cutOff := s.runningThreads()
	// The agent goes with the app: its turn ends while the services stop.
	gen.NodeDelete("acp")
	if _, err := db.Exec(`UPDATE chat_threads SET is_generating = 0 WHERE id = 'acp'`); err != nil {
		t.Fatal(err)
	}
	s.closeDatabase(cutOff)
	if s.db != nil {
		t.Fatal("the database is still the server's")
	}

	// The next start: what is flagged is reset and handed to the recovery.
	next, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	now := time.Now()
	rows, err := next.Query(`SELECT id, updated_at FROM chat_threads WHERE is_generating = 1`)
	if err != nil {
		t.Fatal(err)
	}
	var resets []startup.Reset
	for rows.Next() {
		var id, at string
		if err := rows.Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		resets = append(resets, startup.Reset{ID: id, UpdatedAt: &at})
	}
	rows.Close()
	got, err := recoveryThreads(context.Background(), next, resets, now)
	if err != nil {
		t.Fatal(err)
	}
	resumed := map[string]bool{}
	for _, r := range got {
		resumed[r.id] = true
	}
	if len(got) != 2 || !resumed["acp"] || !resumed["long"] {
		t.Fatalf("resumed %v, want acp and long", resumed)
	}
}

// Nothing was running, or there is no database: nothing is written or made.
func TestKeepGeneratingMakesNoDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), store.DBFile)
	keepGenerating(path, []string{"a"}, time.Now())
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(m) != 0 {
		t.Fatalf("left %v behind", m)
	}
}
