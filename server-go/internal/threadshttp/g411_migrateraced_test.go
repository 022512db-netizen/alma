package threadshttp

import (
	"context"
	"database/sql"
	"testing"
)

// G411: a GET that saw the one-time path migration due, but found it made
// by a read beside it once its write began, answers in Go instead of
// deferring "path migration changed before the write" and waking Node.
func TestG411MigrationMadeBesideIt(t *testing.T) {
	db, _, _ := setupB26(t)
	settled(t, db)
	exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"chronology":`+chron0+`}`)
	ctx := context.Background()
	run := func() bool {
		t.Helper()
		var migrated bool
		if err := writeTx(ctx, db, func(tx *sql.Tx) (err error) {
			_, migrated, err = migrateTreeRead(tx, "t", false)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return migrated
	}
	if !run() {
		t.Fatal("the first read did not migrate")
	}
	if run() {
		t.Fatal("migrated twice")
	}
	if err := RepairForRead(ctx, db, "t"); err != nil {
		t.Fatal(err)
	}
}
