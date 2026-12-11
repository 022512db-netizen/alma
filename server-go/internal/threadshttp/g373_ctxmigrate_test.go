package threadshttp

import (
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G373: getActivePathMessages (context-usage, context-images) makes
// getThreadWithMessages' lazy repairs in Go as GET does: a thread not yet
// migrated, or one whose path names only gone messages, answers in Go
// instead of deferring "path not rebuilt" and waking Node.
func TestG373ContextUsageMigrates(t *testing.T) {
	stored := func(t *testing.T, db *sql.DB) (string, string) {
		t.Helper()
		var m, u string
		if err := db.QueryRow(`SELECT metadata, updated_at FROM chat_threads WHERE id = 't'`).Scan(&m, &u); err != nil {
			t.Fatal(err)
		}
		return m, u
	}
	gauge := func(*jsonx.Object) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("contextWindow", 1000.0)
		o.Set("fixedOverhead", 0.0)
		o.Set("wireRatio", 1.0)
		o.Set("hostZone", "UTC")
		return o
	}
	const p = "/api/threads/t/context-usage?model=a:b"

	t.Run("one-time migration", func(t *testing.T) {
		db, reg, svc := setupB26(t)
		svc.Node = (&b29Node{resp: gauge}).call
		settled(t, db)
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"chronology":`+chron0+`}`)
		got := routetest.Obj(t, reg, "GET", p, "", 200)
		if got.Val("threadId") != "t" || got.Val("totalTokens") == 0.0 {
			t.Fatalf("usage: %s", jsonx.Marshal(got))
		}
		if m, u := stored(t, db); m != `{"activePath":["u","a"],"chronology":`+chron0+`,"_activePathRebuilt":true}` || u != ts {
			t.Fatalf("stored %s at %s", m, u)
		}
	})

	t.Run("dead path", func(t *testing.T) {
		db, reg, svc := setupB26(t)
		svc.Node = (&b29Node{resp: gauge}).call
		thread(t, db, "t", "T", `{"activePath":["gone1","gone2"],"chronology":`+chron0+`}`)
		got := routetest.Obj(t, reg, "GET", p, "", 200)
		if s := string(jsonx.Marshal(got)); s != `{"threadId":"t","usagePercent":0,"totalTokens":0,"contextWindow":128000}` {
			t.Fatalf("usage: %s", s)
		}
		if m, _ := stored(t, db); m == `{"activePath":["gone1","gone2"],"chronology":`+chron0+`}` {
			t.Fatalf("not repaired: %s", m)
		}
	})

	t.Run("kill switch", func(t *testing.T) {
		t.Setenv("ALMA_NODE_READ_REPAIR", "1")
		t.Setenv("ALMA_NODE_GEN_PATH_MIGRATE", "1")
		db, reg, svc := setupB26(t)
		svc.Node = (&b29Node{resp: gauge}).call
		settled(t, db)
		const before = `{"activePath":["u","a"],"chronology":` + chron0 + `}`
		exec(t, db, `UPDATE chat_threads SET metadata = ?`, before)
		if _, err := routetest.Do(t, reg, "GET", p, ""); err == nil {
			t.Fatal("answered in Go behind the kill switch")
		}
		if m, _ := stored(t, db); m != before {
			t.Fatalf("written behind the kill switch: %s", m)
		}
	})
}
