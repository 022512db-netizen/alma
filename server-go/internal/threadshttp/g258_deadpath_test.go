package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

const g258Empty = `{"firstUserMessageAt":null,"lastUserMessageAt":null,"coverage":"active-path"}`

// G258: a thread with no message rows whose activePath names only gone
// messages is read in Go, with Node's writes: the one-time migration (the
// guard refuses every entry), the dangling drop (_activePathRebuilt false),
// the chronology refresh, updatedAt kept; the next read is the empty-thread
// migration's.
func TestG258DeadPathNotRebuilt(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	thread(t, db, "t", "T", `{"x":1,"activePath":["gone1","gone2","gone3","gone4"]}`)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	want := `{"x":1,"activePath":[],"_activePathRebuilt":false,"chronology":` + g258Empty + `}`
	if m := js(got.Val("metadata")); m != want {
		t.Fatalf("metadata = %s", m)
	}
	if m := js(got.Val("messages")); m != `[]` {
		t.Fatalf("messages = %s", m)
	}
	var stored, updated string
	if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&stored, &updated); err != nil {
		t.Fatal(err)
	}
	if stored != want || updated != ts {
		t.Fatalf("stored %s at %s", stored, updated)
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_updated" {
		t.Fatalf("broadcasts = %v", *log)
	}

	// The next read migrates the now empty path; the chronology is the same.
	got = routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	if m := js(got.Val("metadata")); m != `{"x":1,"activePath":[],"_activePathRebuilt":true,"chronology":`+g258Empty+`}` {
		t.Fatalf("second metadata = %s", m)
	}
	if len(*log) != 1 {
		t.Fatalf("second read broadcast: %v", *log)
	}
}

// A rebuilt thread skips the migration; an unchanged chronology is not
// written or broadcast.
func TestG258DeadPathRebuilt(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	thread(t, db, "t", "T", `{"activePath":["gone"],"_activePathRebuilt":true,"chronology":`+g258Empty+`}`)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
	want := `{"activePath":[],"_activePathRebuilt":false,"chronology":` + g258Empty + `}`
	if m := js(got.Val("metadata")); m != want {
		t.Fatalf("metadata = %s", m)
	}
	var stored string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&stored); err != nil || stored != want {
		t.Fatalf("stored %s %v", stored, err)
	}
	if len(*log) != 0 {
		t.Fatalf("broadcasts = %v", *log)
	}
}

// A windowed read makes the repairs but not the chronology refresh; a
// before-anchor that was on the dead path is gone (409), with the repairs
// kept as Node's transaction keeps them.
func TestG258DeadPathWindow(t *testing.T) {
	db, reg, log := setupB22(t, nil)
	thread(t, db, "t", "T", `{"activePath":["gone"]}`)
	got := routetest.Obj(t, reg, "GET", "/api/threads/t?tail=5", "", 200)
	if m := js(got.Val("metadata")); m != `{"activePath":[],"_activePathRebuilt":false}` {
		t.Fatalf("metadata = %s", m)
	}
	if js(got.Val("messages")) != `[]` || js(got.Val("messagesTotal")) != `0` || js(got.Val("messagesOffset")) != `0` {
		t.Fatalf("window = %s", js(got))
	}
	if len(*log) != 0 {
		t.Fatalf("broadcasts = %v", *log)
	}

	db, reg, _ = setupB22(t, nil)
	thread(t, db, "t", "T", `{"activePath":["gone"]}`)
	routetest.Obj(t, reg, "GET", "/api/threads/t?before=gone", "", 409)
	var stored string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&stored); err != nil || stored != `{"activePath":[],"_activePathRebuilt":false}` {
		t.Fatalf("stored %s %v", stored, err)
	}
}

// A generating thread, a path entry that is not a string, and the kill
// switch are not this repair's: the read defers and nothing is written.
func TestG258DeadPathLeftToNode(t *testing.T) {
	for _, name := range []string{"generating", "kill", "non-string"} {
		t.Run(name, func(t *testing.T) {
			meta := `{"activePath":["gone"]}`
			if name == "kill" {
				t.Setenv("ALMA_NODE_DEAD_PATH", "1")
			}
			if name == "non-string" {
				meta = `{"activePath":[1]}`
			}
			db, reg, _ := setupB22(t, nil)
			thread(t, db, "t", "T", meta)
			if name == "generating" {
				exec(t, db, `UPDATE chat_threads SET is_generating = 1`)
			}
			isDefer(t, reg, "GET", "/api/threads/t", "")
			var stored string
			if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&stored); err != nil || stored != meta {
				t.Fatalf("written: %s %v", stored, err)
			}
		})
	}
}
