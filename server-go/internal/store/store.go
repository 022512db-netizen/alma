// Package store opens the SQLite database the Node server owns
// (<data dir>/chat_threads.db) for the routes the Go server answers. Node
// creates and migrates the schema; the Go server opens the file only once
// Node is up, in WAL mode with Node's busy timeout, and writes in
// BEGIN IMMEDIATE transactions so a read-modify-write never upgrades a
// read lock under a concurrent Node writer.
package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DBFile is the database's name inside the data directory.
const DBFile = "chat_threads.db"

// DataDir is where the Node server keeps its data (electron/headless/
// electron-shim.ts userData): ALMA_DATA_DIR, else the platform default.
func DataDir() string {
	if d := os.Getenv("ALMA_DATA_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "alma")
	case "windows":
		if a := os.Getenv("APPDATA"); a != "" {
			return filepath.Join(a, "alma")
		}
		return filepath.Join(home, "AppData", "Roaming", "alma")
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "alma")
	}
	return filepath.Join(home, ".local", "share", "alma")
}

// Open opens the database at path, with sqlite-vec loaded on every
// connection (driver.go).
func Open(path string) (*sql.DB, error) {
	c, err := newConnector(DSN(path))
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(c)
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// OpenReadOnly opens another SQLite file read-only (better-sqlite3's
// {readonly: true}) through the same driver and scan rules as Open. The
// file is opened on first use, like sql.Open.
func OpenReadOnly(path string) (*sql.DB, error) {
	c, err := newConnector(uriPath(path) + "?mode=ro&_timefmt=sqlite")
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(c), nil
}

// TableExists reports whether the schema has a table (Node may be older or
// newer than the Go code reading it).
func TableExists(db *sql.DB, name string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return n > 0, err
}

// DSN is path as a SQLite "file:" URI with the server's settings: Node's
// busy timeout, WAL, better-sqlite3's 16 MB page cache (its
// SQLITE_DEFAULT_CACHE_SIZE; a vec0 scan rereads 6 MB vector chunks, and
// SQLite's 2 MB default makes Node's memory search 5x slower), BEGIN
// IMMEDIATE for every transaction, and time values left as the strings Node
// wrote (driver.go).
func DSN(path string) string {
	return uriPath(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-16000)&_txlock=immediate&_timefmt=sqlite"
}

// uriPath is path as a SQLite "file:" URI without a query. SQLite decodes
// %XX in a URI path and ends the path at ? or #. A Windows path keeps its
// drive letter: "file:C:/x/y.db".
func uriPath(path string) string {
	r := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")
	return "file:" + r.Replace(filepath.ToSlash(path))
}
