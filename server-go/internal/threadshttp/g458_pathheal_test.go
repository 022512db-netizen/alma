package threadshttp

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const g458Retry = `{"id":"a2","role":"assistant","parts":[{"type":"text","text":"again"}]}`

// g458Thread is settled(t, db) with a retry a2 of a (slot a, created t2)
// and the stored path meta.
func g458Thread(t *testing.T, db *sql.DB, meta string) {
	t.Helper()
	settled(t, db)
	row(t, db, "a2", "t", "u", t2, g458Retry)
	exec(t, db, `UPDATE chat_messages SET slot_id = 'a' WHERE id = 'a2'`)
	exec(t, db, `UPDATE chat_threads SET metadata = ?`, meta)
}

func g458Stored(t *testing.T, db *sql.DB) (meta, updated string) {
	t.Helper()
	if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&meta, &updated); err != nil {
		t.Fatal(err)
	}
	return meta, updated
}

// G458: a path with two members of one slot keeps the last; a path entry
// with no row is dropped, with _activePathRebuilt false so the next read
// runs the one-time migration; the read answers the healed path, updatedAt
// kept and nothing broadcast while the chronology is the same.
func TestG458PathHeal(t *testing.T) {
	for _, c := range []struct{ name, path, want, ids string }{
		{"duplicate slot", `["u","a","a2"]`, `{"activePath":["u","a2"],"_activePathRebuilt":true,"chronology":` + chron0 + `}`, "u,a2"},
		{"dangling", `["u","gone","a"]`, `{"activePath":["u","a"],"_activePathRebuilt":false,"chronology":` + chron0 + `}`, "u,a"},
		{"both", `["u","a2","gone","a"]`, `{"activePath":["u","a"],"_activePathRebuilt":false,"chronology":` + chron0 + `}`, "u,a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, reg, log := setupB22(t, nil)
			g458Thread(t, db, `{"activePath":`+c.path+`,"_activePathRebuilt":true,"chronology":`+chron0+`}`)
			got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
			if m := js(got.Val("metadata")); m != c.want {
				t.Fatalf("metadata = %s", m)
			}
			if ids := g458IDs(got); ids != c.ids {
				t.Fatalf("messages = %s", ids)
			}
			if meta, updated := g458Stored(t, db); meta != c.want || updated != ts {
				t.Fatalf("stored %s at %s", meta, updated)
			}
			if len(*log) != 0 {
				t.Fatalf("broadcasts = %v", *log)
			}
			// The next read is a plain one, or the one-time migration's.
			routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
			if meta, _ := g458Stored(t, db); meta != `{"activePath":["`+strings.ReplaceAll(c.ids, ",", `","`)+`"],"_activePathRebuilt":true,"chronology":`+chron0+`}` {
				t.Fatalf("second read stored %s", meta)
			}
		})
	}
}

// The retry's version metadata after the dedupe.
func TestG458PathHealVersions(t *testing.T) {
	db, reg, _ := setupB22(t, nil)
	g458Thread(t, db, `{"activePath":["u","a","a2"],"_activePathRebuilt":true,"chronology":`+chron0+`}`)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t?tail=1", "", 200)
	msgs := got.Val("messages").([]any)
	if len(msgs) != 1 || js(msgs[0].(*jsonx.Object).Val("metadata")) != `{"slotId":"a","depth":0,"versionIndex":1,"versionCount":2}` {
		t.Fatalf("window = %s", js(got))
	}
	if js(got.Val("messagesTotal")) != `2` {
		t.Fatalf("total = %s", js(got.Val("messagesTotal")))
	}
}

// An orphan row, a generating thread, a path the migration has not
// rebuilt, and the kill switch are not this repair's: the read defers and
// nothing is written.
func TestG458PathHealLeftToNode(t *testing.T) {
	for _, name := range []string{"orphan", "generating", "kill"} {
		t.Run(name, func(t *testing.T) {
			if name == "kill" {
				t.Setenv("ALMA_NODE_PATH_HEAL", "1")
			}
			meta := `{"activePath":["u","gone","a"],"_activePathRebuilt":true,"chronology":` + chron0 + `}`
			db, reg, _ := setupB22(t, nil)
			g458Thread(t, db, meta)
			switch name {
			case "orphan":
				row(t, db, "o", "t", "nope", t2, `{"role":"user"}`)
			case "generating":
				exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
			}
			isDefer(t, reg, "GET", "/api/threads/t", "")
			if got, _ := g458Stored(t, db); got != meta {
				t.Fatalf("written: %s", got)
			}
		})
	}
}

// ReadThreadRepaired (a cron routine's or a herdr follow-up's read) makes
// the same repairs, and the migration after a drop, then reads.
func TestG458ReadThreadRepaired(t *testing.T) {
	db, _, _ := setupB22(t, nil)
	g458Thread(t, db, `{"activePath":["u","gone","a2"],"_activePathRebuilt":true,"chronology":`+chron0+`}`)
	th, err := ReadThreadRepaired(context.Background(), db, "t")
	if err != nil || th == nil {
		t.Fatalf("read: %v", err)
	}
	if ids := g458IDs(th); ids != "u,a2" {
		t.Fatalf("messages = %s", ids)
	}
	if meta, _ := g458Stored(t, db); meta != `{"activePath":["u","a2"],"_activePathRebuilt":true,"chronology":`+chron0+`}` {
		t.Fatalf("stored %s", meta)
	}
}

// g458IDs is the ids of a read's messages, joined by commas.
func g458IDs(th *jsonx.Object) string {
	var ids []string
	for _, v := range th.Val("messages").([]any) {
		ids = append(ids, v.(*jsonx.Object).Val("id").(string))
	}
	return strings.Join(ids, ",")
}
