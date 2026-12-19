package feishubridge

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/chanbind"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// A feishu chat bound to a bot is talking to that bot: it continues the
// bot's DM thread instead of getting a thread of its own.
func TestBoundChatTalksToBot_feishu(t *testing.T) {
	path := filepath.Join(t.TempDir(), store.DBFile)
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('dm_mira', 'Mira', 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	var asked []string
	s := New(Config{Logf: func(string, ...any) {}, DB: func() *sql.DB { return db },
		BoundChannel: func(_ context.Context, p, chat string) (chanbind.Binding, bool) {
			asked = append(asked, p)
			if p != "feishu" || chat != "chat_42" {
				return chanbind.Binding{}, false
			}
			return chanbind.Binding{BotID: "bot_mira", BotName: "Mira", ThreadID: "dm_mira"}, true
		}})
	b := newBot(s, "p", "feishu")
	for i := 0; i < 2; i++ {
		id, isNew, err := b.getOrCreateMapping("chat_42", "u1", nil, nil)
		if err != nil || id != "dm_mira" || isNew {
			t.Fatalf("bound chat #%d → %q new=%v err=%v", i, id, isNew, err)
		}
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_threads`).Scan(&n)
	if n != 1 {
		t.Fatalf("a bound chat made a thread: %d", n)
	}
	if len(asked) == 0 || asked[0] != "feishu" {
		t.Fatalf("binding asked for platform %v", asked)
	}
	if _, ok := b.binding("chat_7"); ok {
		t.Fatal("unbound chat has a binding")
	}
}
