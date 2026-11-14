package msgtree

import (
	"context"
	"errors"
	"testing"
)

// TestInsertKeepDepth (B30): the notice row: the parent from the path, the
// depth Node passes (threadNoticeCore: addMessage's default 0).
func TestInsertKeepDepth(t *testing.T) {
	db := setup(t, sp(`{"title":"x","activePath":["a","b"]}`), "a", "b")
	r := req("c", nil, 0)
	r.ParentFromPath, r.KeepDepth = true, true
	if err := Insert(context.Background(), db, r); err != nil {
		t.Fatal(err)
	}
	if got, want := rowState(t, db, "c"), `b|c|0||{"id":"x","role":"user","parts":[{"type":"text","text":"hi"}]}|`+tNow+`|{"source":"app"}|`+tNow+`|`+tNow; got != want {
		t.Errorf("row = %s\nwant %s", got, want)
	}
	if meta, _ := threadState(t, db); meta != `{"title":"x","activePath":["a","b","c"]}` {
		t.Errorf("metadata = %s", meta)
	}
}

// TestInsertRequireIdle (B30): a thread whose is_generating is set inside
// the transaction defers and writes nothing; false or NULL lets it in.
func TestInsertRequireIdle(t *testing.T) {
	for _, tc := range []struct {
		gen      any
		deferred bool
	}{{1, true}, {0, false}, {nil, false}} {
		db := setup(t, sp(`{"activePath":["a"]}`), "a")
		if _, err := db.Exec(`ALTER TABLE chat_threads ADD COLUMN is_generating INTEGER DEFAULT 0`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE chat_threads SET is_generating = ?`, tc.gen); err != nil {
			t.Fatal(err)
		}
		r := req("c", nil, 0)
		r.ParentFromPath, r.KeepDepth, r.RequireIdle = true, true, true
		err := Insert(context.Background(), db, r)
		if tc.deferred {
			if !errors.Is(err, ErrDefer) {
				t.Fatalf("is_generating=%v: err %v, want ErrDefer", tc.gen, err)
			}
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE id = 'c'`).Scan(&n)
			if meta, upd := threadState(t, db); n != 0 || meta != `{"activePath":["a"]}` || upd != t0 {
				t.Fatalf("deferred insert wrote: rows %d meta %s updated %s", n, meta, upd)
			}
			continue
		}
		if err != nil {
			t.Fatalf("is_generating=%v: %v", tc.gen, err)
		}
	}
}
