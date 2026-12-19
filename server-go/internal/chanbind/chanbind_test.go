package chanbind

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/channelcontinue"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), store.DBFile)
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func active(t *testing.T, db *sql.DB, platform, chat, user string) (string, bool) {
	t.Helper()
	var id string
	var attached bool
	err := db.QueryRow(`SELECT thread_id, attached FROM channel_mappings WHERE platform = ? AND external_chat_id = ? AND external_user_id = ? AND is_active = 1`,
		platform, chat, user).Scan(&id, &attached)
	if err == sql.ErrNoRows {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return id, attached
}

// A bound chat's messages go to the bot's DM thread (attached, like
// /continue); unbinding gives each sender its own thread back.
func TestRouteAndRelease(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	for _, id := range []string{"dm", "own"} {
		exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES (?, ?, 'c', 'u')`, id, id)
	}
	// The Feishu chat had a thread of its own before it was bound.
	exec(t, db, `INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at) VALUES ('m1', 'feishu', 'oc_1', 'ou_a', 'own', 1, 'c', '2026-12-01T00:00:00.000Z')`)

	b := Binding{BotID: "bot_1", BotName: "Mira", ThreadID: "dm"}
	for i := 0; i < 2; i++ { // the second call finds it already routed
		got, err := Route(ctx, db, "feishu", "oc_1", "ou_a", b)
		if err != nil || got != "dm" {
			t.Fatalf("Route #%d = %q, %v", i, got, err)
		}
		if id, att := active(t, db, "feishu", "oc_1", "ou_a"); id != "dm" || !att {
			t.Fatalf("active mapping %q attached=%v", id, att)
		}
	}
	// A sender with no history of its own in the chat.
	if got, err := Route(ctx, db, "feishu", "oc_1", "ou_b", b); err != nil || got != "dm" {
		t.Fatalf("Route ou_b = %q, %v", got, err)
	}
	if !channelcontinue.IsAttached(db, "dm") {
		t.Fatal("the DM thread should read as attached: the app's thread, not forked")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_threads`).Scan(&n)
	if n != 2 {
		t.Fatalf("routing made threads: %d", n)
	}

	if err := Release(ctx, db, "feishu", "oc_1", "dm"); err != nil {
		t.Fatal(err)
	}
	if id, att := active(t, db, "feishu", "oc_1", "ou_a"); id != "own" || att {
		t.Fatalf("ou_a after release: %q attached=%v, want its own thread back", id, att)
	}
	if id, _ := active(t, db, "feishu", "oc_1", "ou_b"); id != "" {
		t.Fatalf("ou_b after release: %q, want none (a new thread on its next message)", id)
	}
	// Another chat on the same thread is left alone.
	if _, err := Route(ctx, db, "weixin", "wx_1", "wx_1", b); err != nil {
		t.Fatal(err)
	}
	if err := Release(ctx, db, "feishu", "oc_1", "dm"); err != nil {
		t.Fatal(err)
	}
	if id, _ := active(t, db, "weixin", "wx_1", "wx_1"); id != "dm" {
		t.Fatalf("weixin chat lost its binding: %q", id)
	}
}

func TestRouteErrorsAndPlatforms(t *testing.T) {
	ctx := context.Background()
	if _, err := Route(ctx, nil, "telegram", "1", "1", Binding{ThreadID: "x"}); err == nil {
		t.Fatal("nil db")
	}
	db := testDB(t)
	if _, err := Route(ctx, db, "telegram", "1", "1", Binding{}); err == nil {
		t.Fatal("no thread")
	}
	for _, p := range []string{"telegram", "discord", "feishu", "lark", "weixin"} {
		if !ValidPlatform(p) {
			t.Fatal(p)
		}
	}
	if ValidPlatform("slack") || ValidPlatform("") {
		t.Fatal("unknown platform accepted")
	}
	if s := LockedReply(channelcontinue.ZH, "Mira"); !strings.Contains(s, "「Mira」") {
		t.Fatal(s)
	}
	if s := LockedReply(channelcontinue.EN, "Mira"); !strings.Contains(s, "belongs to Mira") {
		t.Fatal(s)
	}
}
