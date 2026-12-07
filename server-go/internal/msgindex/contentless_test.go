package msgindex

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

func TestWriteAndDeleteFTSContentless(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	must(`CREATE TABLE messages_fts_map (message_id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, fts_rowid INTEGER NOT NULL)`)
	must(`CREATE UNIQUE INDEX idx_messages_fts_map_rowid ON messages_fts_map(fts_rowid)`)
	must(`CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content, content='', contentless_delete=1)`)
	must(`INSERT INTO fts_metadata (key, value) VALUES ('fts_map_v1', '1'), ('messages_fts_contentless', '1')`)

	if err := WriteFTS(ctx, db, "m1", "t1", "initial kubernetes pod"); err != nil {
		t.Fatalf("WriteFTS initial: %v", err)
	}
	if err := WriteFTS(ctx, db, "m1", "t1", "updated wayland compositor"); err != nil {
		t.Fatalf("WriteFTS update: %v", err)
	}

	var oldHits, newHits int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts WHERE messages_fts MATCH '"kubernetes"'`).Scan(&oldHits); err != nil || oldHits != 0 {
		t.Fatalf("expected 0 hits for replaced token, got %d (err=%v)", oldHits, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts JOIN messages_fts_map m ON m.fts_rowid = messages_fts.rowid WHERE messages_fts MATCH '"wayland"' AND m.message_id = 'm1'`).Scan(&newHits); err != nil || newHits != 1 {
		t.Fatalf("expected 1 hit for updated token, got %d (err=%v)", newHits, err)
	}

	if err := DeleteFTS(ctx, db, "m1"); err != nil {
		t.Fatalf("DeleteFTS: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts WHERE messages_fts MATCH '"wayland"'`).Scan(&newHits); err != nil || newHits != 0 {
		t.Fatalf("expected 0 hits after DeleteFTS, got %d (err=%v)", newHits, err)
	}
	var mapLeft int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages_fts_map`).Scan(&mapLeft); err != nil || mapLeft != 0 {
		t.Fatalf("expected empty messages_fts_map, got %d (err=%v)", mapLeft, err)
	}
}
