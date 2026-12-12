package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G469: a context-usage read Go leaves to Node says why the thread's
// one-time activePath migration was not made in Go.
func TestG469NotRebuiltWhy(t *testing.T) {
	const p = "/api/threads/t/context-usage?model=a:b"
	for _, c := range []struct {
		name, sql, why string
		off            bool
	}{
		{name: "odd createdAt", sql: `UPDATE chat_messages SET created_at = '2024-01-01 00:00:00' WHERE id = 'a'`, why: "path not rebuilt: createdAt not strict ISO"},
		{name: "generating", sql: `UPDATE chat_threads SET is_generating = 1`, why: "path not rebuilt: generating in Node"},
		{name: "kill switch", why: "path not rebuilt: migration off", off: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.off {
				t.Setenv("ALMA_NODE_GEN_PATH_MIGRATE", "1")
			}
			db, reg, _ := setupB26(t)
			settled(t, db)
			exec(t, db, `UPDATE chat_threads SET metadata = ?`, `{"activePath":["u","a"],"chronology":`+chron0+`}`)
			if c.sql != "" {
				exec(t, db, c.sql)
			}
			_, err := routetest.Do(t, reg, "GET", p, "")
			if got := httpx.DeferWhy(err); got != c.why {
				t.Fatalf("why %q (%v)", got, err)
			}
		})
	}
}
