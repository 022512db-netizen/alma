package dbrow

import (
	"errors"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

var tbl = &Table{Name: "t", Cols: []Col{
	{Key: "id", Name: "id", Kind: Text, NotNull: true},
	{Key: "sortOrder", Name: "sort_order", Kind: Int, NotNull: true},
	{Key: "data", Name: "data_json", Kind: JSON},
	{Key: "note", Name: "note", Kind: Text},
}}

func parse(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Object)
}

func TestUpdateSetLikeDrizzle(t *testing.T) {
	// Column order, unknown keys ignored, JSON stringified, null for a
	// nullable column.
	set, args, err := tbl.UpdateSet(parse(t, `{"note":null,"other":1,"data":{"b":1,"a":[2]},"sortOrder":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if set != `"sort_order" = ?, "data_json" = ?, "note" = ?` {
		t.Fatalf("set = %s", set)
	}
	if args[0] != int64(3) || args[1] != `{"b":1,"a":[2]}` || args[2] != nil {
		t.Fatalf("args = %#v", args)
	}
	for _, body := range []string{
		`{"note":true}`, `{"note":5}`, `{"note":{}}`, // better-sqlite3 throws / affinity coerces
		`{"sortOrder":1.5}`, `{"sortOrder":"2"}`, `{"sortOrder":null}`, // not an integer / NOT NULL
		`{"data":"x"}`, `{"data":5}`,
	} {
		if _, _, err := tbl.UpdateSet(parse(t, body)); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: err = %v, want defer", body, err)
		}
	}
}

func TestScanAndSortOrder(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (id TEXT PRIMARY KEY, sort_order INTEGER NOT NULL, data_json TEXT, note TEXT);
		INSERT INTO t VALUES ('a', 4, '{"z":1,"2":true}', NULL)`); err != nil {
		t.Fatal(err)
	}
	row, err := tbl.One(db, `WHERE id = ?`, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonx.MarshalString(row); got != `{"id":"a","sortOrder":4,"data":{"2":true,"z":1},"note":null}` {
		t.Fatalf("row = %s", got)
	}
	if row, _ := tbl.One(db, `WHERE id = ?`, "none"); row != nil {
		t.Fatalf("missing row = %v", row)
	}
	tx, _ := db.Begin()
	defer tx.Rollback()
	if n, err := NextSortOrder(tx, "t"); err != nil || n != int64(5) {
		t.Fatalf("NextSortOrder = %v, %v", n, err)
	}
	tx.Exec(`DELETE FROM t`)
	if n, err := NextSortOrder(tx, "t"); err != nil || n != int64(0) {
		t.Fatalf("NextSortOrder (empty) = %v, %v", n, err)
	}
}

func TestReorderIDs(t *testing.T) {
	if _, isArr, _ := ReorderIDs(parse(t, `{"orderedIds":"a"}`)); isArr {
		t.Fatal("string taken for an array")
	}
	if ids, isArr, err := ReorderIDs(parse(t, `{"orderedIds":["a",null]}`)); !isArr || err != nil || len(ids) != 2 {
		t.Fatalf("ids = %v %v %v", ids, isArr, err)
	}
	if _, _, err := ReorderIDs(parse(t, `{"orderedIds":["a",1]}`)); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("number id: %v", err)
	}
}

func TestEncodeReferenceSegmentAndID(t *testing.T) {
	if got := EncodeReferenceSegment("a b(c)!'*~-_.é/"); got != "a%20b%28c%29%21%27%2A~-_.%C3%A9%2F" {
		t.Fatalf("encoded = %s", got)
	}
	if id := NewID(); !regexp.MustCompile(`^[0-9a-z]{18,}$`).MatchString(id) {
		t.Fatalf("id = %s", id)
	}
}
