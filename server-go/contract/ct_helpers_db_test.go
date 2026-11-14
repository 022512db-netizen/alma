//go:build contract

package contract

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

// Seeding messages_fts (Node's fts5 index) needs the module the Wasm build
// keeps apart, as the server's own store does.
func init() { sqlite3.AutoExtension(func(c *sqlite3.Conn) error { return fts5.Register(c) }) }

// ctDB opens the server's own database (ALMA_CT_DATA/chat_threads.db, set
// by scripts/contract.sh) to seed rows that no HTTP route creates, such as
// the inbox items only a live IMAP poll inserts. It writes rows exactly as
// Node's own writer would; the routes under test then read them over HTTP.
// The test is skipped when the data directory is not known.
func ctDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := os.Getenv("ALMA_CT_DATA")
	if dir == "" {
		t.Skip("ALMA_CT_DATA is not set; run server-go/scripts/contract.sh")
	}
	u := url.URL{Scheme: "file", Path: filepath.Join(dir, "chat_threads.db"), RawQuery: "_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	return db
}

// ctExec runs one statement on db, failing the test on error.
func ctExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}
