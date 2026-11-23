package schema

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// The goldens are Node's dumps (scripts/schema-golden.sh writes them from a
// Node-only migration); Go's migration must reproduce them.

func migrateDump(t *testing.T, path string, times int) string {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < times; i++ {
		res, err := Migrate(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Pending) > 0 {
			t.Fatalf("pending: %v", res.Pending)
		}
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	out, err := Dump(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("differs from testdata/%s; got:\n%s", name, got)
	}
}

func TestFreshMatchesNode(t *testing.T) {
	checkGolden(t, "schema.golden", migrateDump(t, filepath.Join(t.TempDir(), "a.db"), 1))
}

// A first launch: the data directory is not there yet (Node's headless
// entry makes it after Go migrated).
func TestFreshDataDir(t *testing.T) {
	checkGolden(t, "schema.golden", migrateDump(t, filepath.Join(t.TempDir(), "data", "chat_threads.db"), 1))
}

func TestIdempotent(t *testing.T) {
	checkGolden(t, "schema.golden", migrateDump(t, filepath.Join(t.TempDir(), "a.db"), 3))
}

func TestOldShapeMatchesNode(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")
	if _, err := Migrate(ctx, path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := OldFixture(ctx, db); err != nil {
		t.Fatal(err)
	}
	db.Close()
	checkGolden(t, "schema-old.golden", migrateDump(t, path, 1))
}

// Data Go does not port is left to Node, and nothing is recorded for it:
// an FTS rebuild over a message with a surrogate escape (JS's lone
// surrogates). Without one, Go rebuilds it.
func TestPendingLeavesDataToNode(t *testing.T) {
	testFtsRebuild(t, `\ud83d\ude00 hi`, []string{"rebuildFtsIndex"})
	testFtsRebuild(t, `hi 你好`, nil)
}

func testFtsRebuild(t *testing.T, text string, pending []string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	if _, err := Migrate(ctx, path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM fts_metadata`,
		`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('t', 't', '', '')`,
		`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at, metadata) VALUES ('m', 't', '{"role":"user","parts":[{"type":"text","text":"` + text + `"}]}', '', '', '', '{}')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	res, err := Migrate(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Pending, ",") != strings.Join(pending, ",") {
		t.Fatalf("%q: pending = %v", text, res.Pending)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n, v int
	db.QueryRow(`SELECT count(*) FROM messages_fts`).Scan(&n)
	db.QueryRow(`SELECT count(*) FROM fts_metadata WHERE key = 'version'`).Scan(&v)
	if want := len(pending) == 0; (n == 1) != want || (v == 1) != want {
		t.Fatalf("%q: fts rows %d, version rows %d", text, n, v)
	}
}

func TestInGoKillSwitch(t *testing.T) {
	for _, env := range []string{"ALMA_NODE_GEN_SCHEMA", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(env, func(t *testing.T) {
			if !InGo() {
				t.Fatal("off without the env")
			}
			t.Setenv(env, "1")
			if InGo() {
				t.Fatal("still on")
			}
		})
	}
}
