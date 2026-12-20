package threadshttp

import (
	"database/sql"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestListRowsMatchSQLOrder: the list sorted in Go comes out in the bytes
// and order SQLite's ORDER BY gave, with mixed-type keys, NULLs, many ties
// and enough metadata to make SQLite's sorter spill (and, after a delete,
// little enough that it does not).
func TestListRowsMatchSQLOrder(t *testing.T) {
	db, _, _ := setup(t)
	rng := rand.New(rand.NewSource(11))
	keys := []any{nil, int64(0), int64(1), int64(2), 1.5, 0.0, "1", ""}
	pick := func() any { return keys[rng.Intn(len(keys))] }
	for i := 0; i < 600; i++ {
		meta := fmt.Sprintf(`{"activePath":["a","b"],"savedTails":{},"pad":"%s","n":%d}`, strings.Repeat("x", rng.Intn(12000)), i)
		if i%37 == 0 {
			meta = `{ "activePath" : [], "x": 1 }` // not canonical
		}
		var app any
		if i%9 == 0 {
			app = "app"
		}
		stamps := []string{"2026-01-01T00:00:00.000Z", "2026-01-02T00:00:00.000Z", "2026-01-02T00:00:00.001Z"}
		var updated any = stamps[rng.Intn(len(stamps))]
		exec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at, prompt_app_id, is_favorited, is_favorite_pinned, favorite_pinned_order) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("t%04d-%d", rng.Intn(10000), i), "T", meta, ts, updated, app, pick(), pick(), pick())
	}
	check := func(name string) {
		t.Helper()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		want, err := threadsTable.AllRaw(tx, listOrder)
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := listRows(tx, threadsTable.Columns())
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		if string(jsonx.Marshal(got)) != string(jsonx.Marshal(want)) {
			for i := range want {
				if string(jsonx.Marshal(got[i])) != string(jsonx.Marshal(want[i])) {
					t.Fatalf("%s: row %d\n got %s\nwant %s", name, i, jsonx.Marshal(got[i].(*jsonx.Object).Val("id")), jsonx.Marshal(want[i].(*jsonx.Object).Val("id")))
				}
			}
			t.Fatalf("%s: %d rows, want %d", name, len(got), len(want))
		}
		items, err := listItems(tx)
		old, oldErr := listItemsSQL(tx)
		if err != oldErr || string(jsonx.Marshal(items)) != string(jsonx.Marshal(old)) {
			t.Fatalf("%s: listItems differs (%v, was %v)", name, err, oldErr)
		}
	}
	check("spilling sort")
	exec(t, db, `CREATE INDEX idx_threads_prompt_app_id ON chat_threads(prompt_app_id)`)
	check("spilling sort, index")
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":[]}' WHERE rowid % 3 = 0`)
	exec(t, db, `DELETE FROM chat_threads WHERE rowid % 4 = 0`)
	check("small sort")
}

// listItemsSQL is listItems as it read before listRows: SQLite's ORDER BY.
func listItemsSQL(tx *sql.Tx) ([]any, error) {
	cols := strings.Replace(threadsTable.Columns(), `"metadata"`,
		`CASE WHEN json_valid("metadata") THEN json_remove("metadata", '$.activePath', '$.savedTails') ELSE "metadata" END`, 1)
	rows, err := tx.Query(`SELECT ` + cols + ` FROM "chat_threads" ` + listOrder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		o, err := threadsTable.ScanRaw(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func TestSQLiteCompare(t *testing.T) {
	for _, c := range []struct {
		a, b any
		want int
	}{
		{nil, int64(0), -1}, {int64(1), 1.0, 0}, {int64(2), 1.5, 1}, {1.5, int64(2), -1},
		{int64(9007199254740993), 9007199254740992.0, 1}, {int64(5), "1", -1}, {"b", "a", 1},
		{"a", []byte("a"), -1}, {[]byte{2}, []byte{1}, 1}, {"", "", 0},
	} {
		if got := sqliteCompare(c.a, c.b); got != c.want {
			t.Errorf("%#v vs %#v: %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
