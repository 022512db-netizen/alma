package refs_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G22: the thread provider's FTS top-up on the real schema: threads only
// the message FTS finds, each scored 10, subtitled with the excerpt of its
// window's first message ("" for one with no text). The wants are Node's
// (TestCtG22IdleReads compares the same seed with Node's answers).
func TestSearchThreadFTSTopUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tok := "g22ftsabc123"
	for i, m := range []string{
		`{"id":"a0","role":"user","parts":[{"type":"text","text":"hello @[Notes](alma://thread/g22x), not indexed"}]}`,
		`{"id":"a1","role":"assistant","parts":[{"type":"reasoning","text":"hm"},{"type":"text","text":"first"},{"type":"text","text":"  see @[Notes](alma://thread/g22x) for\n` + tok + `  "},{"type":"text","text":"  "}]}`,
		`{"id":"b0","role":"user","parts":[]}`,
	} {
		th := tok + "-" + string("aab"[i])
		at := "2020-01-0" + string(rune('1'+i)) + "T00:00:00.000Z"
		mustExec(t, db, `INSERT OR IGNORE INTO chat_threads (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`, th, "G22 "+string("aab"[i]), at, at)
		mid := th + "-m" + string(rune('0'+i))
		mustExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?)`, mid, th, m, at, at, at)
		if i > 0 {
			mustExec(t, db, `INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, mid, th, "x "+tok)
		}
	}
	s := &refs.Service{DB: func() *sql.DB { return db }}
	g := router.New("")
	s.Register(g)
	for _, c := range []struct{ path, want string }{
		{"/api/refs/search?q=" + tok + "&kinds=thread", `{"query":"` + tok + `","results":[{"uri":"alma://thread/` + tok + `-b","kind":"thread","id":"` + tok + `-b","title":"G22 b","subtitle":"","score":10},{"uri":"alma://thread/` + tok + `-a","kind":"thread","id":"` + tok + `-a","title":"G22 a","subtitle":"hello @Notes, not indexed","score":10}]}`},
		{"/api/refs/search?q=" + tok + "&kinds=thread&threadId=" + tok + "-a", `{"query":"` + tok + `","results":[{"uri":"alma://thread/` + tok + `-b","kind":"thread","id":"` + tok + `-b","title":"G22 b","subtitle":"","score":10}]}`},
	} {
		req := httptest.NewRequest("GET", c.path, nil)
		w := httptest.NewRecorder()
		err := g.Lookup(req).Handler(w, req, nil, false)
		code, body := w.Code, strings.TrimSpace(w.Body.String())
		if err != nil || code != 200 || body != c.want {
			t.Errorf("%s:\n got %d %s %v\nwant %s", c.path, code, body, err, c.want)
		}
	}
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}
