package msgindex

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestText(t *testing.T) {
	for raw, want := range map[string]string{
		`{"parts":[{"type":"text","text":"a"},{"type":"text","text":""},{"type":"file"},null,"x",{"type":"text","text":3},{"type":"text","text":"b"}]}`: "a\nb",
		`{"parts":{},"content":[{"type":"text","text":"c"}]}`: "c",
		`{"parts":[],"content":[{"type":"text","text":"c"}]}`: "",
		`{"content":"plain"}`:          "",
		`[{"type":"text","text":"a"}]`: "",
		`"str"`:                        "",
		`not json`:                     "",
	} {
		got, ok := TextFromJSON(raw)
		if !ok || got != want {
			t.Errorf("%s: %q %v, want %q", raw, got, ok, want)
		}
	}
	if _, ok := TextFromJSON(`{"parts":[{"type":"text","text":"\uD800"}]}`); ok {
		t.Error("lone surrogate not handed to Node")
	}
	v, _ := jsonx.Parse([]byte(`{"parts":[{"type":"text","text":"x"}]}`))
	if Text(v) != "x" {
		t.Error("Text")
	}
}

func TestTokenize(t *testing.T) {
	for _, s := range []string{"", "hello world", "émoji 😀"} {
		if got, ok := Tokenize(s); !ok || got != s {
			t.Errorf("%q: %q %v", s, got, ok)
		}
	}
	for _, s := range []string{"中文", "mixed 日本語", "カタカナ", "한국어", "㐀"} {
		if _, ok := Tokenize(s); ok {
			t.Errorf("%q not handed to Node", s)
		}
	}
}

func open(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`,
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, slot_id TEXT)`,
		`CREATE TABLE reference_links (id INTEGER PRIMARY KEY AUTOINCREMENT, from_uri TEXT NOT NULL, to_uri TEXT NOT NULL, to_kind TEXT NOT NULL, label TEXT, thread_id TEXT, message_id TEXT, slot_id TEXT, role TEXT, source TEXT NOT NULL DEFAULT 'message', created_at TEXT NOT NULL)`,
		`INSERT INTO chat_messages VALUES ('m1', 'slot1'), ('m2', NULL)`,
		`INSERT INTO messages_fts VALUES ('m1', 't', 'old'), ('m9', 't', 'keep')`,
		`INSERT INTO reference_links (from_uri,to_uri,to_kind,source,message_id,created_at) VALUES ('alma://thread/t/message/slot1','alma://project/old','project','message','m1','x'),('alma://thread/t/message/slot1','alma://project/manual','project','manual','m1','x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestWriteFTS(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	if err := WriteFTS(ctx, db, "m1", "t", "new text"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFTS(ctx, db, "m2", "t", ""); err != nil {
		t.Fatal(err)
	}
	if err := WriteFTS(ctx, db, "m9", "t", "中文"); !errors.Is(err, ErrNode) {
		t.Fatalf("CJK: %v", err)
	}
	got := dump(t, db, `SELECT message_id || ':' || content FROM messages_fts ORDER BY message_id`)
	if got != "m1:new text|m9:keep" {
		t.Fatal(got)
	}
}

func TestReferenceLinks(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)
	text := "see @[P](alma://project/p), @[P again](alma://project/p), @[me](alma://thread/t/message/slot1) and @[T](alma://THREAD/x)"
	if err := ReferenceLinks(ctx, db, "m1", "t", nil, text, now); !errors.Is(err, ErrNode) {
		t.Fatalf("role: %v", err)
	}
	if err := ReferenceLinks(ctx, db, "m1", "t", "assistant", text, now); err != nil {
		t.Fatal(err)
	}
	got := dump(t, db, `SELECT from_uri||' '||to_uri||' '||to_kind||' '||coalesce(label,'-')||' '||thread_id||' '||message_id||' '||slot_id||' '||role||' '||source||' '||created_at FROM reference_links WHERE source='message' ORDER BY id`)
	want := "alma://thread/t/message/slot1 alma://project/p project P t m1 slot1 assistant message 2026-01-02T03:04:05.006Z|" +
		"alma://thread/t/message/slot1 alma://thread/x thread T t m1 slot1 assistant message 2026-01-02T03:04:05.006Z"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if n := dump(t, db, `SELECT count(*) FROM reference_links WHERE source='manual'`); n != "1" {
		t.Fatalf("manual edge touched: %s", n)
	}
	// No slot: the message id is the slot.
	if err := ReferenceLinks(ctx, db, "m2", "t", "user", "@[P](alma://project/p)", now); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, db, `SELECT from_uri FROM reference_links WHERE message_id='m2'`); got != "alma://thread/t/message/m2" {
		t.Fatal(got)
	}
	// No token: every edge of the message goes, whatever its source.
	if err := ReferenceLinks(ctx, db, "m1", "t", nil, "plain [x](https://e.invalid)", now); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, db, `SELECT count(*) FROM reference_links WHERE message_id='m1'`); got != "0" {
		t.Fatal(got)
	}
}

func dump(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	r, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var out []string
	for r.Next() {
		var s string
		if err := r.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return strings.Join(out, "|")
}
