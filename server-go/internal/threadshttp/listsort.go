package threadshttp

import (
	"bytes"
	"database/sql"
	"slices"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// listRows is ScanRaw over `SELECT cols FROM "chat_threads" ` + listOrder with the sort
// done here. SQLite sorted every selected row, metadata and all, and past
// the connection's 2 MB cache its sorter wrote them to a temp file and read
// them back: two fifths of a thread list's CPU. The order is SQLite's:
// listOrder's keys compared as SQLite compares values (DESC: NULL last),
// ties in rowid order, the order its stable sorter keeps from the scan.
// ok=false is a key value this does not compare (the caller runs the SQL).
func listRows(tx dbtx, cols string) (out []any, ok bool, err error) {
	rows, err := tx.Query(`SELECT "is_favorited", "is_favorite_pinned", "favorite_pinned_order", "updated_at", "rowid", ` + cols + ` FROM "chat_threads" WHERE "prompt_app_id" IS NULL`)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	type item struct {
		keys  [4]any
		rowid int64
		row   *jsonx.Object
	}
	var items []item
	ks := &listKeyScanner{rows: rows}
	sc := threadsTable.Scanner(true)
	for rows.Next() {
		o, err := sc.Scan(ks)
		if err != nil {
			return nil, false, err
		}
		for _, k := range ks.keys {
			if sqliteClass(k) < 0 {
				return nil, false, nil
			}
		}
		items = append(items, item{ks.keys, ks.rowid, o})
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	slices.SortFunc(items, func(a, b item) int {
		for k := range a.keys {
			if c := sqliteCompare(a.keys[k], b.keys[k]); c != 0 {
				return -c // DESC
			}
		}
		return cmpOrdered(a.rowid, b.rowid)
	})
	out = make([]any, len(items))
	for i, it := range items {
		out[i] = it.row
	}
	return out, true, nil
}

// listKeyScanner scans listRows' leading key columns and rowid, then the
// table's columns into dest.
type listKeyScanner struct {
	rows  *sql.Rows
	keys  [4]any
	rowid int64
	args  []any
}

func (s *listKeyScanner) Scan(dest ...any) error {
	s.keys = [4]any{}
	s.args = append(s.args[:0], &s.keys[0], &s.keys[1], &s.keys[2], &s.keys[3], &s.rowid)
	s.args = append(s.args, dest...)
	return s.rows.Scan(s.args...)
}

// sqliteClass is a value's storage class in SQLite's sort order (NULL,
// numbers, text, blob); -1 for a driver value that is none of them.
func sqliteClass(v any) int {
	switch v.(type) {
	case nil:
		return 0
	case int64, float64:
		return 1
	case string:
		return 2
	case []byte:
		return 3
	}
	return -1
}

// sqliteCompare is sqlite3MemCompare under the BINARY collation for values
// sqliteClass knows.
func sqliteCompare(a, b any) int {
	ca, cb := sqliteClass(a), sqliteClass(b)
	if ca != cb {
		if ca < cb {
			return -1
		}
		return 1
	}
	switch x := a.(type) {
	case int64:
		switch y := b.(type) {
		case int64:
			return cmpOrdered(x, y)
		case float64:
			return intFloatCompare(x, y)
		}
	case float64:
		switch y := b.(type) {
		case int64:
			return -intFloatCompare(y, x)
		case float64:
			return cmpOrdered(x, y)
		}
	case string:
		return strings.Compare(x, b.(string))
	case []byte:
		return bytes.Compare(x, b.([]byte))
	}
	return 0
}

func cmpOrdered[T int64 | float64](x, y T) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// intFloatCompare is sqlite3IntFloatCompare: i against r without losing
// the integer's precision.
func intFloatCompare(i int64, r float64) int {
	if r < -9223372036854775808.0 {
		return 1
	}
	if r >= 9223372036854775808.0 {
		return -1
	}
	if c := cmpOrdered(i, int64(r)); c != 0 {
		return c
	}
	return cmpOrdered(float64(i), r)
}
