package threadshttp

import (
	"context"
	"errors"
	"testing"
)

// G261: a read outside GET makes Node's lazy repairs first, broadcasts
// nothing, and answers in Go; the kill switch and a generating thread leave
// it to Node with nothing written.
func TestG261ReadThreadRepaired(t *testing.T) {
	ctx := context.Background()
	ids := func(t *testing.T, th any) string {
		t.Helper()
		var s string
		for _, m := range th.([]any) {
			s += m.(interface{ Val(string) any }).Val("id").(string) + ","
		}
		return s
	}

	t.Run("tree migration", func(t *testing.T) {
		db, _, log := setupB22(t, nil)
		settled(t, db)
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"k":1}`)
		th, err := ReadThreadRepaired(ctx, db, "t")
		if err != nil || th == nil {
			t.Fatalf("read: %v %v", th, err)
		}
		if got := ids(t, th.Val("messages")); got != "u,a," {
			t.Fatalf("messages %s", got)
		}
		var rebuilt int
		var k float64
		if err := db.QueryRow(`SELECT json_extract(metadata, '$._activePathRebuilt'), json_extract(metadata, '$.k') FROM chat_threads WHERE id = 't'`).Scan(&rebuilt, &k); err != nil || rebuilt != 1 || k != 1 {
			t.Fatalf("stored rebuilt %d k %v %v", rebuilt, k, err)
		}
		if len(*log) != 0 {
			t.Fatalf("broadcasts = %v", *log)
		}
	})

	t.Run("dead path", func(t *testing.T) {
		db, _, log := setupB22(t, nil)
		thread(t, db, "t", "T", `{"x":1,"activePath":["gone1","gone2"]}`)
		th, err := ReadThreadRepaired(ctx, db, "t")
		if err != nil || th == nil {
			t.Fatalf("read: %v %v", th, err)
		}
		want := `{"x":1,"activePath":[],"_activePathRebuilt":false,"chronology":` + g258Empty + `}`
		if m := js(th.Val("metadata")); m != want {
			t.Fatalf("metadata = %s", m)
		}
		if m := js(th.Val("messages")); m != `[]` {
			t.Fatalf("messages = %s", m)
		}
		var s string
		if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&s); err != nil || s != want {
			t.Fatalf("stored %s %v", s, err)
		}
		if len(*log) != 0 {
			t.Fatalf("broadcasts = %v", *log)
		}
	})

	for _, name := range []string{"kill", "generating"} {
		t.Run(name, func(t *testing.T) {
			if name == "kill" {
				t.Setenv("ALMA_NODE_READ_REPAIR", "1")
			}
			db, _, _ := setupB22(t, nil)
			settled(t, db)
			const before = `{"activePath":["u","a"],"k":1}`
			exec(t, db, `UPDATE chat_threads SET metadata = ?`, before)
			if name == "generating" {
				exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
			}
			if _, err := ReadThreadRepaired(ctx, db, "t"); !errors.Is(err, errDefer) {
				t.Fatalf("err = %v, want defer", err)
			}
			var s string
			if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&s); err != nil || s != before {
				t.Fatalf("written: %s %v", s, err)
			}
		})
	}

	t.Run("missing", func(t *testing.T) {
		db, _, _ := setupB22(t, nil)
		if th, err := ReadThreadRepaired(ctx, db, "nope"); th != nil || err != nil {
			t.Fatalf("%v %v", th, err)
		}
	})
}
