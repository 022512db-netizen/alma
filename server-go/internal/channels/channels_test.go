package channels

import (
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL);
CREATE TABLE channel_mappings (id TEXT PRIMARY KEY, platform TEXT NOT NULL, external_chat_id TEXT NOT NULL,
 external_user_id TEXT NOT NULL, thread_id TEXT NOT NULL, is_active INTEGER DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
`

func TestList(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db })
	for _, q := range []string{
		`INSERT INTO chat_threads VALUES ('t1', 'Chat one'), ('t2', '')`,
		`INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, created_at, updated_at) VALUES
		 ('a', 'telegram', 'c1', 'u', 't1', 'x', '2026-01-01'),
		 ('b', 'telegram', 'c2', 'u', 't2', 'x', '2026-01-03'),
		 ('c', 'telegram', 'c3', 'u', 'gone', 'x', '2026-01-02'),
		 ('d', 'discord', 'c4', 'u', 't1', 'x', '2026-01-02')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	got := routetest.Obj(t, reg, "GET", "/api/channels/telegram", "", 200)
	want := `{"channels":[{"externalChatId":"c2","label":"c2","lastActive":"2026-01-03"},{"externalChatId":"c3","label":"c3","lastActive":"2026-01-02"},{"externalChatId":"c1","label":"Chat one","lastActive":"2026-01-01"}]}`
	if s := string(jsonx.Marshal(got)); s != want {
		t.Fatalf("got %s", s)
	}
	if s := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/channels/lark", "", 200))); s != `{"channels":[]}` {
		t.Fatalf("lark %s", s)
	}
	// `alma weixin list` (Discord: smithereens).
	if s := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/channels/weixin", "", 200))); s != `{"channels":[]}` {
		t.Fatalf("weixin %s", s)
	}
	if s := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/channels/slack", "", 400))); s != `{"error":"Invalid platform"}` {
		t.Fatalf("slack %s", s)
	}
}
