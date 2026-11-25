package threadshttp

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// The one-time activePath migration of a thread with messages
// (getThreadWithMessages' tree walk) is Go's: GET stores {...metadata,
// activePath, _activePathRebuilt: true} with updatedAt kept, no broadcast
// when the chronology is unchanged, and answers the read; RepairForRead and
// MigratePathForTurn (a Go turn's start) leave the thread the same way.
func TestPathMigrateTreeWalk(t *testing.T) {
	meta := func(t *testing.T, db *sql.DB) (string, string) {
		t.Helper()
		var m, u string
		if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&m, &u); err != nil {
			t.Fatal(err)
		}
		return m, u
	}
	retry := func(t *testing.T, db *sql.DB) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES ('a2', 't', 'u', 'a', ?, ?, ?, ?)`,
			`{"id":"a2","role":"assistant","parts":[{"type":"text","text":"again"}]}`, t2, t2, t2); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("path kept", func(t *testing.T) {
		db, reg, log := setupB22(t, nil)
		settled(t, db)
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"chronology":`+chron0+`}`)
		routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
		if m, u := meta(t, db); m != `{"activePath":["u","a"],"chronology":`+chron0+`,"_activePathRebuilt":true}` || u != ts {
			t.Fatalf("stored %s at %s", m, u)
		}
		if len(*log) != 0 {
			t.Fatalf("broadcasts = %v", *log)
		}
	})

	t.Run("walk replaces a corrupted path", func(t *testing.T) {
		db, reg, _ := setupB22(t, nil)
		settled(t, db)
		retry(t, db)
		// Both versions of the slot on the path: the walk keeps the latest.
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a","a2"],"chronology":`+chron0+`,"k":1}`)
		got := routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
		const want = `{"activePath":["u","a2"],"chronology":` + chron0 + `,"k":1,"_activePathRebuilt":true}`
		if m := js(got.Val("metadata")); m != want {
			t.Fatalf("metadata = %s", m)
		}
		if m, _ := meta(t, db); m != want {
			t.Fatalf("stored %s", m)
		}
	})

	t.Run("migration and refresh in one transaction", func(t *testing.T) {
		db, reg, log := setupB22(t, nil)
		settled(t, db)
		// No chronology stored: Node's read migrates, then refreshes it, and
		// its GET broadcasts the refresh once.
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"k":1}`)
		routetest.Obj(t, reg, "GET", "/api/threads/t", "", 200)
		const want = `{"activePath":["u","a"],"k":1,"_activePathRebuilt":true,"chronology":` + chron0 + `}`
		if m, u := meta(t, db); m != want || u != ts {
			t.Fatalf("stored %s at %s", m, u)
		}
		if len(*log) != 1 || (*log)[0].typ != "thread_updated" {
			t.Fatalf("broadcasts = %v", *log)
		}

		// The read needs a write Go does not make (an image part, the
		// refresh behind its kill switch): the migration rolls back with
		// it, and the read is Node's.
		for name, mutate := range map[string]string{
			"image part":     `UPDATE chat_messages SET message = '{"role":"user","parts":[{"type":"file","mediaType":"image/png","url":"data:x"}]}' WHERE id = 'u'`,
			"refresh killed": ``,
		} {
			t.Run(name, func(t *testing.T) {
				if mutate == "" {
					t.Setenv("ALMA_NODE_GEN_THREAD_REFRESH", "1")
				}
				db, reg, log := setupB22(t, nil)
				settled(t, db)
				const before = `{"activePath":["u","a"],"k":1}`
				exec(t, db, `UPDATE chat_threads SET metadata = ?`, before)
				if mutate != "" {
					exec(t, db, mutate)
				}
				isDefer(t, reg, "GET", "/api/threads/t", "")
				if err := RepairForRead(context.Background(), db, "t"); err != nil {
					t.Fatal(err)
				}
				if m, _ := meta(t, db); m != before {
					t.Fatalf("half a read written: %s", m)
				}
				if len(*log) != 0 {
					t.Fatalf("broadcasts = %v", *log)
				}
			})
		}
	})

	t.Run("unreliable tree keeps the path", func(t *testing.T) {
		db, _, _ := setupB22(t, nil)
		settled(t, db)
		// A second root slot: Node does not walk, it only sets the flag.
		exec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES ('r', 't', NULL, 'r', '{"role":"user","parts":[]}', ?, ?, ?)`, t2, t2, t2)
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u"],"chronology":`+chron0+`}`)
		if err := RepairForRead(context.Background(), db, "t"); err != nil {
			t.Fatal(err)
		}
		if m, _ := meta(t, db); m != `{"activePath":["u"],"chronology":`+chron0+`,"_activePathRebuilt":true}` {
			t.Fatalf("stored %s", m)
		}
	})

	t.Run("turn start on a generating thread", func(t *testing.T) {
		db, reg, _ := setupB22(t, nil)
		settled(t, db)
		const before = `{"activePath":["u","a"],"chronology":` + chron0 + `}`
		exec(t, db, `UPDATE chat_threads SET metadata = ?, is_generating = 1`, before)
		// Node's turn (not live): the read is Node's, nothing written.
		isDefer(t, reg, "GET", "/api/threads/t", "")
		if err := RepairForRead(context.Background(), db, "t"); err != nil {
			t.Fatal(err)
		}
		if m, _ := meta(t, db); m != before {
			t.Fatalf("Node's generating thread written: %s", m)
		}
		// A Go turn's start migrates it as Node's turn start would.
		if err := MigratePathForTurn(context.Background(), db, "t"); err != nil {
			t.Fatal(err)
		}
		if m, u := meta(t, db); m != `{"activePath":["u","a"],"chronology":`+chron0+`,"_activePathRebuilt":true}` || u != ts {
			t.Fatalf("stored %s at %s", m, u)
		}
	})

	for _, env := range []string{"ALMA_NODE_GEN_PATH_MIGRATE", "ALMA_NODE_GEN_OWNER"} {
		t.Run("kill "+env, func(t *testing.T) {
			t.Setenv(env, "1")
			db, reg, _ := setupB22(t, nil)
			settled(t, db)
			const before = `{"activePath":["u","a"],"chronology":` + chron0 + `}`
			exec(t, db, `UPDATE chat_threads SET metadata = ?`, before)
			isDefer(t, reg, "GET", "/api/threads/t", "")
			if err := MigratePathForTurn(context.Background(), db, "t"); err != nil {
				t.Fatal(err)
			}
			if m, _ := meta(t, db); m != before {
				t.Fatalf("written under the kill switch: %s", m)
			}
		})
	}

	t.Run("loose created_at is Node's", func(t *testing.T) {
		db, reg, _ := setupB22(t, nil)
		settled(t, db)
		const before = `{"activePath":["u","a"],"chronology":` + chron0 + `}`
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, before)
		exec(t, db, `UPDATE chat_messages SET created_at = 'yesterday' WHERE id = 'a'`)
		isDefer(t, reg, "GET", "/api/threads/t", "")
		if m, _ := meta(t, db); m != before {
			t.Fatalf("written: %s", m)
		}
	})
}
