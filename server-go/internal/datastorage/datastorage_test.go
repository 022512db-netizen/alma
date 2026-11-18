package datastorage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

func TestReclaim(t *testing.T) {
	p := filepath.Join(t.TempDir(), store.DBFile)
	db, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"PRAGMA journal_mode = WAL",
		"CREATE TABLE bloat (x TEXT)",
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 300) INSERT INTO bloat SELECT printf('%.4000c', 'x') FROM n",
		"DROP TABLE bloat",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	before, after, err := Reclaim(context.Background(), db, p)
	if err != nil {
		t.Fatal(err)
	}
	if before <= after || after != Bytes(p) {
		t.Fatalf("before %d after %d now %d", before, after, Bytes(p))
	}
	if fi, err := os.Stat(p + "-wal"); err == nil && fi.Size() != 0 {
		t.Fatalf("wal %d bytes", fi.Size())
	}
	var mode, free int64
	if err := db.QueryRow("PRAGMA auto_vacuum").Scan(&mode); err != nil || mode != 2 {
		t.Fatalf("auto_vacuum %d %v", mode, err)
	}
	if err := db.QueryRow("PRAGMA freelist_count").Scan(&free); err != nil || free != 0 {
		t.Fatalf("freelist %d %v", free, err)
	}
	if Bytes(filepath.Join(t.TempDir(), "none.db")) != 0 {
		t.Fatal("missing files count 0")
	}
}
