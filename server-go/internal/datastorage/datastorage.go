// Package datastorage is the Go port of GET /api/data/storage and POST
// /api/data/reclaim (electron/server.ts, databaseService.storageBytes and
// reclaimSpace): Settings → Data's database size and its "Reclaim space"
// button.
//
// storage answers {bytes}: the sizes of chat_threads.db and its -wal file,
// a missing file counting 0. reclaim runs reclaimSpace on one connection:
// wal_checkpoint(TRUNCATE), the size before, auto_vacuum = INCREMENTAL when
// it is not already 2, VACUUM, another TRUNCATE checkpoint, and answers
// {before, after}.
//
// Go defers what it would not answer as Node does: no database yet ("Database
// not initialized"), and any SQLite error before the answer (Node's 500
// carries better-sqlite3's message, which Go's driver words differently).
// Nothing a failed step left behind changes what Node then does: a
// checkpoint is idempotent and a failed VACUUM changes nothing.
//
// ALMA_NODE_DATA_STORAGE=1 keeps both routes in Node.
package datastorage

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// Group is the route group's kill-switch name.
const Group = "data-storage"

// Enabled is false under ALMA_NODE_DATA_STORAGE=1.
func Enabled() bool { return os.Getenv("ALMA_NODE_DATA_STORAGE") != "1" }

// Service serves the two routes.
type Service struct {
	DataDir string
	DB      func() *sql.DB
}

// Register adds the routes unless the kill switch is set.
func (s *Service) Register(r *router.Registry) {
	if !Enabled() {
		return
	}
	r.Handle(http.MethodGet, "/api/data/storage", Group, false, s.storage)
	r.Handle(http.MethodPost, "/api/data/reclaim", Group, false, s.reclaim)
}

func (s *Service) dbPath() string { return filepath.Join(s.DataDir, store.DBFile) }

// Bytes is storageBytes: the database file and its WAL, each 0 when stat
// fails.
func Bytes(dbPath string) int64 {
	var n int64
	for _, f := range []string{dbPath, dbPath + "-wal"} {
		if fi, err := os.Stat(f); err == nil {
			n += fi.Size()
		}
	}
	return n
}

func (s *Service) storage(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	o := jsonx.NewObject()
	o.Set("bytes", Bytes(s.dbPath()))
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func (s *Service) reclaim(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db := s.DB()
	if db == nil {
		return httpx.ErrDefer
	}
	before, after, err := Reclaim(r.Context(), db, s.dbPath())
	if err != nil {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("before", before)
	o.Set("after", after)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// Reclaim is reclaimSpace, on one connection of db (the auto_vacuum pragma
// only takes effect through the VACUUM on the same connection).
func Reclaim(ctx context.Context, db *sql.DB, dbPath string) (before, after int64, err error) {
	conn, err := db.Conn(context.WithoutCancel(ctx))
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	ctx = context.WithoutCancel(ctx) // Node's call is synchronous: a client gone midway changes nothing
	if err := checkpoint(ctx, conn); err != nil {
		return 0, 0, err
	}
	before = Bytes(dbPath)
	// PRAGMA auto_vacuum answers the connection's copy of the header, read
	// when its last read transaction began; another connection (Node's, a
	// tool's) may have VACUUMed since. A read refreshes it first, as the
	// statements Node's connection runs between calls do.
	var one int64
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&one); err != nil {
		return 0, 0, err
	}
	var mode int64
	if err := conn.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return 0, 0, err
	}
	if mode != 2 {
		if _, err := conn.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
			return 0, 0, err
		}
	}
	if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
		return 0, 0, err
	}
	if err := checkpoint(ctx, conn); err != nil {
		return 0, 0, err
	}
	return before, Bytes(dbPath), nil
}

// checkpoint runs wal_checkpoint(TRUNCATE), reading its row as
// db.pragma() does (a busy checkpoint is not an error).
func checkpoint(ctx context.Context, conn *sql.Conn) error {
	var busy, logN, ckpt int64
	return conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logN, &ckpt)
}
