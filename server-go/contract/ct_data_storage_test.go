//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// GET /api/data/storage and POST /api/data/reclaim (server.ts →
// databaseService.storageBytes / reclaimSpace; Go's internal/datastorage):
// the size is the database file plus its WAL, and Reclaim space checkpoints,
// turns on incremental auto-vacuum for a database made without it, VACUUMs
// (no free pages left) and checkpoints again (an empty WAL). The bodies'
// shape and key order, and those effects, are in
// testdata/data_storage.golden (recorded in node mode).
func TestCtDataStorage(t *testing.T) {
	// route: GET /api/data/storage
	// route: POST /api/data/reclaim
	c := newClient(t)
	db := ctDB(t)
	dbPath := filepath.Join(os.Getenv("ALMA_CT_DATA"), "chat_threads.db")
	size := func(p string) int64 {
		fi, err := os.Stat(p)
		if err != nil {
			return 0
		}
		return fi.Size()
	}
	onDisk := func() int64 { return size(dbPath) + size(dbPath+"-wal") }
	// A fresh connection each read: an open one can keep the header it
	// read before the server's VACUUM.
	pragma := func(q string) int64 {
		var n int64
		if err := ctDB(t).QueryRow("PRAGMA " + q).Scan(&n); err != nil {
			t.Fatalf("PRAGMA %s: %v", q, err)
		}
		return n
	}
	num := regexp.MustCompile(`\d+`)
	var lines []string

	// A database from before incremental auto-vacuum, with free pages.
	ctExec(t, db, "PRAGMA auto_vacuum = NONE")
	ctExec(t, db, "VACUUM")
	ctExec(t, db, "CREATE TABLE ct_reclaim_bloat (x TEXT)")
	ctExec(t, db, "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 400) INSERT INTO ct_reclaim_bloat SELECT printf('%.4000c', 'x') FROM n")
	ctExec(t, db, "DROP TABLE ct_reclaim_bloat")
	if pragma("auto_vacuum") != 0 || pragma("freelist_count") == 0 {
		t.Fatalf("setup: auto_vacuum %d, freelist %d", pragma("auto_vacuum"), pragma("freelist_count"))
	}
	lines = append(lines, "setup auto_vacuum=0 freelist>0")

	// storage matches the files on disk (a background write may land
	// between the two reads: try again).
	var st *ctResp
	ok := false
	for i := 0; i < 5 && !ok; i++ {
		st = c.get("/api/data/storage").Want(200)
		ok = string(st.Body) == `{"bytes":`+itoa64(onDisk())+`}`
	}
	if !ok {
		t.Fatalf("storage %s, on disk %d", st.Body, onDisk())
	}
	lines = append(lines, "storage "+num.ReplaceAllString(string(st.Body), "N")+" = db + wal")

	rc := c.post("/api/data/reclaim", nil).Want(200)
	got := rc.Obj()
	before, _ := got["before"].(float64)
	after, _ := got["after"].(float64)
	lines = append(lines, "reclaim "+num.ReplaceAllString(string(rc.Body), "N"))
	if before <= after {
		t.Fatalf("reclaim freed nothing: %s", rc.Body)
	}
	lines = append(lines, "before > after")
	lines = append(lines, "auto_vacuum="+itoa64(pragma("auto_vacuum"))+" freelist="+itoa64(pragma("freelist_count")))

	// Again: already incremental, nothing to free.
	rc2 := c.post("/api/data/reclaim", nil).Want(200).Obj()
	lines = append(lines, "again auto_vacuum="+itoa64(pragma("auto_vacuum"))+" keys="+strings.Join(objKeys(rc2), ","))
	goldenCompare(t, "data_storage.golden", lines)
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func objKeys(m map[string]any) []string {
	var ks []string
	for _, k := range []string{"before", "after", "bytes", "error"} {
		if _, ok := m[k]; ok {
			ks = append(ks, k)
		}
	}
	return ks
}
