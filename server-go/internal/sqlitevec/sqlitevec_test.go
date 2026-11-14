package sqlitevec_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/sqlitevec"
	"github.com/yetone/alma/server-go/internal/store"
)

// The DDL electron/memory-service.ts createTables runs (memories without
// its later user_id migration, which vec0 doesn't care about).
func createNodeSchema(t testing.TB, db *sql.DB, dims int) {
	t.Helper()
	mustExec(t, db, `CREATE TABLE IF NOT EXISTS memories (
		id TEXT PRIMARY KEY, content TEXT NOT NULL, metadata TEXT NOT NULL,
		thread_id TEXT, message_id TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	mustExec(t, db, fmt.Sprintf(`CREATE VIRTUAL TABLE IF NOT EXISTS memory_embeddings USING vec0(
		memory_id TEXT PRIMARY KEY,
		embedding FLOAT[%d])`, dims))
}

func mustExec(t testing.TB, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func open(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func jsonVec(v []float32) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func blobVec(v []float32) []byte {
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, v)
	return buf.Bytes()
}

func decode(t testing.TB, b []byte) []float32 {
	t.Helper()
	if len(b)%4 != 0 {
		t.Fatalf("embedding blob of %d bytes", len(b))
	}
	v := make([]float32, len(b)/4)
	binary.Read(bytes.NewReader(b), binary.LittleEndian, v)
	return v
}

// insertGo writes a memory the way memory-service.ts addMemory does (row,
// then the vector as JSON text), in one BEGIN IMMEDIATE transaction.
func insertGo(t testing.TB, db *sql.DB, id string, v []float32) {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO memories (id, content, metadata, created_at, updated_at) VALUES (?, ?, '{}', ?, ?)`,
		id, "content "+id, "2026-11-08T00:00:00.000Z", "2026-11-08T00:00:00.000Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO memory_embeddings (memory_id, embedding) VALUES (?, ?)`, id, jsonVec(v)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

type hit struct {
	ID    string
	Score float64
}

// search is memory-service.ts searchMemories' query.
func search(t testing.TB, db *sql.DB, q []float32, limit int) []hit {
	t.Helper()
	rows, err := db.Query(`SELECT memory_id, 1 - vec_distance_cosine(embedding, ?) as score
		FROM memory_embeddings WHERE score >= ? ORDER BY score DESC LIMIT ?`, jsonVec(q), 0, limit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.ID, &h.Score); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func embedding(t testing.TB, db *sql.DB, id string) []float32 {
	t.Helper()
	var b []byte
	if err := db.QueryRow(`SELECT embedding FROM memory_embeddings WHERE memory_id = ?`, id).Scan(&b); err != nil {
		t.Fatalf("embedding %s: %v", id, err)
	}
	return decode(t, b)
}

func integrity(t testing.TB, db *sql.DB) {
	t.Helper()
	var s string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&s); err != nil || s != "ok" {
		t.Fatalf("integrity_check: %q %v", s, err)
	}
}

func count(t testing.TB, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestVersion(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), store.DBFile))
	// Every pooled connection has the extension.
	conns := make([]*sql.Conn, 4)
	for i := range conns {
		c, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		conns[i] = c
		var v string
		if err := c.QueryRowContext(context.Background(), `SELECT vec_version()`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v != sqlitevec.Version {
			t.Fatalf("vec_version() = %q, want %q", v, sqlitevec.Version)
		}
	}
}

func TestVec0RoundTrip(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), store.DBFile))
	createNodeSchema(t, db, 4)

	insertGo(t, db, "x", []float32{1, 0, 0, 0})
	insertGo(t, db, "y", []float32{0, 1, 0, 0})
	// A float32 BLOB is the other input format vec0 takes.
	mustExec(t, db, `INSERT INTO memory_embeddings (memory_id, embedding) VALUES (?, ?)`, "z", blobVec([]float32{0.6, 0.8, 0, 0}))

	if got := embedding(t, db, "z"); fmt.Sprint(got) != "[0.6 0.8 0 0]" {
		t.Fatalf("z = %v", got)
	}
	hits := search(t, db, []float32{1, 0.1, 0, 0}, 2)
	if len(hits) != 2 || hits[0].ID != "x" || hits[1].ID != "z" {
		t.Fatalf("search = %+v", hits)
	}
	if math.Abs(hits[0].Score-0.995037) > 1e-5 {
		t.Fatalf("score = %v", hits[0].Score)
	}

	// vec0's own KNN.
	rows, err := db.Query(`SELECT memory_id, distance FROM memory_embeddings WHERE embedding MATCH ? AND k = 2 ORDER BY distance`, jsonVec([]float32{0, 1, 0, 0}))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		var d float64
		if err := rows.Scan(&id, &d); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if strings.Join(ids, ",") != "y,z" {
		t.Fatalf("MATCH = %v", ids)
	}

	// updateMemory, deleteMemory.
	mustExec(t, db, `UPDATE memory_embeddings SET embedding = ? WHERE memory_id = ?`, jsonVec([]float32{0, 0, 1, 0}), "x")
	if got := embedding(t, db, "x"); fmt.Sprint(got) != "[0 0 1 0]" {
		t.Fatalf("x = %v", got)
	}
	mustExec(t, db, `DELETE FROM memory_embeddings WHERE memory_id = ?`, "y")
	if n := count(t, db, "memory_embeddings"); n != 2 {
		t.Fatalf("count = %d", n)
	}

	// A wrong dimension is vec0's error, not a crash.
	if _, err := db.Exec(`INSERT INTO memory_embeddings (memory_id, embedding) VALUES ('bad', '[1,2]')`); err == nil || !strings.Contains(err.Error(), "Dimension mismatch") {
		t.Fatalf("dimension mismatch: %v", err)
	}

	// ensureVectorTableDimensions / rebuildEmbeddings: drop and recreate.
	mustExec(t, db, `DROP TABLE IF EXISTS memory_embeddings`)
	createNodeSchema(t, db, 1536)
	big := make([]float32, 1536)
	big[7] = 1
	insertGo(t, db, "w", big)
	if hits := search(t, db, big, 1); len(hits) != 1 || hits[0].ID != "w" || math.Abs(hits[0].Score-1) > 1e-6 {
		t.Fatalf("1536 search = %+v", hits)
	}
	integrity(t, db)
}

// testdata/node.db was written by Node (node_vec.cjs create/insert: rows a,
// b, c, FLOAT[4]); see TestNodeInterop for how to regenerate it.
func TestNodeFixture(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), store.DBFile)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	db := open(t, path)

	for id, want := range map[string]string{"a": "[1 0 0 0]", "b": "[0 1 0 0]", "c": "[0.5 0.5 0 0]"} {
		if got := fmt.Sprint(embedding(t, db, id)); got != want {
			t.Fatalf("%s = %s, want %s", id, got, want)
		}
	}
	if hits := search(t, db, []float32{0.9, 0.1, 0, 0}, 3); len(hits) != 3 || hits[0].ID != "a" || hits[1].ID != "c" || hits[2].ID != "b" {
		t.Fatalf("search = %+v", hits)
	}
	insertGo(t, db, "g", []float32{0, 0, 1, 0})
	if hits := search(t, db, []float32{0, 0, 1, 0}, 1); len(hits) != 1 || hits[0].ID != "g" {
		t.Fatalf("search g = %+v", hits)
	}
	mustExec(t, db, `DELETE FROM memory_embeddings WHERE memory_id = 'a'`)
	if n := count(t, db, "memory_embeddings"); n != 3 {
		t.Fatalf("count = %d", n)
	}
	integrity(t, db)
}

type nodeRunner struct {
	t       testing.TB
	modules string
	script  string
	db      string
}

func (n nodeRunner) run(args ...string) string {
	n.t.Helper()
	cmd := exec.Command("node", append([]string{n.script, n.modules, args[0], n.db}, args[1:]...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		n.t.Fatalf("node %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestNodeInterop runs Node (better-sqlite3 + npm sqlite-vec, as Alma
// ships them) against the same database file as the Go driver, while the
// Go pool is open: each reads the other's vectors, and both write
// concurrently under WAL. ALMA_TEST_NODE_MODULES is a node_modules with
// both packages built for the `node` on PATH (on mac1:
// ~/.cache/alma-ct/tree/node_modules). With ALMA_WRITE_NODE_FIXTURE=1 it
// also rewrites testdata/node.db.
func TestNodeInterop(t *testing.T) {
	modules := os.Getenv("ALMA_TEST_NODE_MODULES")
	if modules == "" {
		t.Skip("ALMA_TEST_NODE_MODULES not set")
	}
	script, err := filepath.Abs(filepath.Join("testdata", "node_vec.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	if os.Getenv("ALMA_WRITE_NODE_FIXTURE") == "1" {
		f := nodeRunner{t, modules, script, filepath.Join(dir, "fixture.db")}
		f.run("create", "4")
		f.run("insert", "a", "[1,0,0,0]")
		f.run("insert", "b", "[0,1,0,0]")
		f.run("insert", "c", "[0.5,0.5,0,0]")
		b, err := os.ReadFile(f.db)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join("testdata", "node.db"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	const dims = 8
	n := nodeRunner{t, modules, script, filepath.Join(dir, store.DBFile)}
	t.Logf("node: %s", n.run("create", fmt.Sprint(dims)))
	db := open(t, n.db)

	vec := func(seed float32) []float32 {
		v := make([]float32, dims)
		for i := range v {
			v[i] = seed * float32(i+1) / 10
		}
		v[0] += 3 // keeps vec(1) and vec(-1) within the score >= 0 cut
		return v
	}
	n.run("insert", "node-1", jsonVec(vec(1)))
	insertGo(t, db, "go-1", vec(-1))

	// Go reads Node's row, Node reads Go's.
	if got, want := fmt.Sprint(embedding(t, db, "node-1")), fmt.Sprint(vec(1)); got != want {
		t.Fatalf("Go reading node-1 = %s, want %s", got, want)
	}
	var fromNode struct {
		MemoryID  string    `json:"memory_id"`
		Embedding []float32 `json:"embedding"`
	}
	if err := json.Unmarshal([]byte(n.run("get", "go-1")), &fromNode); err != nil {
		t.Fatal(err)
	}
	if fromNode.MemoryID != "go-1" || fmt.Sprint(fromNode.Embedding) != fmt.Sprint(vec(-1)) {
		t.Fatalf("Node reading go-1 = %+v", fromNode)
	}
	// Both rank the same.
	var nodeHits []struct {
		MemoryID string  `json:"memory_id"`
		Score    float64 `json:"score"`
	}
	if err := json.Unmarshal([]byte(n.run("knn", jsonVec(vec(-1)), "2")), &nodeHits); err != nil {
		t.Fatal(err)
	}
	goHits := search(t, db, vec(-1), 2)
	if len(nodeHits) != 2 || len(goHits) != 2 || nodeHits[0].MemoryID != "go-1" || goHits[0].ID != "go-1" ||
		math.Abs(nodeHits[1].Score-goHits[1].Score) > 1e-9 {
		t.Fatalf("node %+v, go %+v", nodeHits, goHits)
	}

	// Concurrent writers: Node and Go each add 500 memories, one
	// transaction per memory, at the same time.
	const each = 500
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		n.run("hammer", "nh-", fmt.Sprint(each), fmt.Sprint(dims))
	}()
	for i := range each {
		insertGo(t, db, fmt.Sprintf("gh-%d", i), vec(float32(i+2)))
	}
	wg.Wait()
	for _, table := range []string{"memories", "memory_embeddings"} {
		if got := count(t, db, table); got != 2+2*each {
			t.Fatalf("%s: %d rows, want %d", table, got, 2+2*each)
		}
	}
	integrity(t, db)
	if got := fmt.Sprint(embedding(t, db, "nh-499")); got == "" {
		t.Fatal("nh-499 missing")
	}
	if err := json.Unmarshal([]byte(n.run("get", "gh-499")), &fromNode); err != nil || fmt.Sprint(fromNode.Embedding) != fmt.Sprint(vec(501)) {
		t.Fatalf("Node reading gh-499 = %+v %v", fromNode, err)
	}
}
