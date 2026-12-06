package msgindex

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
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
		// Startup recovery's injected user turn is never indexed; an
		// assistant quoting it, or a user turn that only mentions it, is.
		`{"role":"user","parts":[{"type":"text","text":"[System: The app was restarted while you were in the middle of a task. Last tools: Bash: {}"}]}`: "",
		`{"role":"user","parts":[{"type":"text","text":"[System: The app was restarted mid-task. 1 interrupted subagent(s)"}]}`:                          "",
		`{"role":"assistant","parts":[{"type":"text","text":"[System: The app was restarted mid-task"}]}`:                                                "[System: The app was restarted mid-task",
		`{"role":"user","parts":[{"type":"text","text":"why [System: The app was restarted mid-task"}]}`:                                                 "why [System: The app was restarted mid-task",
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
	for in, want := range map[string]string{
		"":            "",
		"hello world": "hello world",
		"émoji 😀":     "émoji 😀",
		"中文":          "中文",
		"mixed 日本語":   "mixed  日本 語",
		"南京市长江大桥, ok": "南京市 长江大桥 , ok",
		"カタカナ":        "カ タ カ ナ",
		"a\xff中":      "",
		"\xff no cjk": "\xff no cjk",
	} {
		ok := want != "" || in == ""
		if got, gotOK := Tokenize(in); got != want || gotOK != ok {
			t.Errorf("%q: %q %v, want %q %v", in, got, gotOK, want, ok)
		}
	}
	t.Setenv(JiebaEnv, "1")
	for _, s := range []string{"中文", "mixed 日本語", "カタカナ", "한국어", "㐀"} {
		if _, ok := Tokenize(s); ok {
			t.Errorf("%q not handed to Node with %s=1", s, JiebaEnv)
		}
	}
	if got, ok := Tokenize("hello"); !ok || got != "hello" {
		t.Errorf("kill switch: %q %v", got, ok)
	}
}

// TestTokenizeCorpus holds Tokenize to tokenizeForIndex's output on the
// jieba differential corpus.
func TestTokenizeCorpus(t *testing.T) {
	in, err := os.Open("../jieba/testdata/inputs.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	gz, err := os.Open("../jieba/testdata/expected.jsonl.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	zr, err := gzip.NewReader(gz)
	if err != nil {
		t.Fatal(err)
	}
	a, b := bufio.NewScanner(in), bufio.NewScanner(zr)
	a.Buffer(nil, 1<<22)
	b.Buffer(nil, 1<<22)
	n, bad := 0, 0
	for a.Scan() && b.Scan() {
		n++
		var s string
		var want struct{ Tok string }
		if json.Unmarshal(a.Bytes(), &s) != nil || json.Unmarshal(b.Bytes(), &want) != nil {
			t.Fatalf("line %d does not parse", n)
		}
		if got, ok := Tokenize(s); !ok || got != want.Tok {
			if bad++; bad <= 10 {
				t.Errorf("line %d %q:\n got %q %v\nwant %q", n, s, got, ok, want.Tok)
			}
		}
	}
	if n < 4000 || bad > 0 {
		t.Errorf("%d lines, %d differ", n, bad)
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
	if err := WriteFTS(ctx, db, "m3", "t", "南京市长江大桥"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(JiebaEnv, "1")
	if err := WriteFTS(ctx, db, "m9", "t", "中文"); !errors.Is(err, ErrNode) {
		t.Fatalf("CJK with the kill switch: %v", err)
	}
	got := dump(t, db, `SELECT message_id || ':' || content FROM messages_fts ORDER BY message_id`)
	if got != "m1:new text|m3:南京市 长江大桥|m9:keep" {
		t.Fatal(got)
	}
	if got := dump(t, db, `SELECT message_id FROM messages_fts WHERE messages_fts MATCH '长江大桥'`); got != "m3" {
		t.Fatalf("MATCH: %q", got)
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

// TestReindex: reindexMessageSearchIndex from the stored row — FTS and links
// from its message JSON, nothing for a missing row, ErrNode where Node's
// reading differs.
func TestReindex(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, q := range []string{
		`ALTER TABLE chat_messages ADD COLUMN thread_id TEXT`,
		`ALTER TABLE chat_messages ADD COLUMN message TEXT`,
		`UPDATE chat_messages SET thread_id='t', message='{"role":"assistant","parts":[{"type":"text","text":"南京市长江大桥 @[P](alma://project/p)"},{"type":"tool-x"},{"type":"text","text":"two"}]}' WHERE id='m1'`,
		`UPDATE chat_messages SET thread_id='t', message='{"role":"assistant","parts":[]}' WHERE id='m2'`,
		`INSERT INTO chat_messages (id, slot_id, thread_id, message) VALUES ('s1', NULL, 't', '"{\"role\":\"user\",\"parts\":[{\"type\":\"text\",\"text\":\"str @[P](alma://project/q)\"}]}"'),
			('bad', NULL, 't', '{oops'), ('sur', NULL, 't', '{"role":"user","parts":[{"type":"text","text":"\ud800"}]}'),
			('arr', NULL, 't', '[1]'), ('norole', NULL, 't', '{"parts":[{"type":"text","text":"@[P](alma://project/p)"}]}')`,
		`INSERT INTO messages_fts VALUES ('m2', 't', 'stale')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	for _, id := range []string{"m1", "m2", "s1", "missing"} {
		if err := Reindex(ctx, db, id, now); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	tok, _ := Tokenize("南京市长江大桥 @[P](alma://project/p)\ntwo")
	if got := dump(t, db, `SELECT message_id || ':' || content FROM messages_fts ORDER BY message_id`); got != "m1:"+tok+"|m9:keep|s1:str @[P](alma://project/q)" {
		t.Fatalf("fts: %q", got)
	}
	if got := dump(t, db, `SELECT message_id||' '||from_uri||' '||to_uri||' '||role FROM reference_links WHERE source='message' ORDER BY message_id`); got != "m1 alma://thread/t/message/slot1 alma://project/p assistant|s1 alma://thread/t/message/s1 alma://project/q user" {
		t.Fatalf("links: %q", got)
	}
	for _, id := range []string{"bad", "sur", "arr", "norole"} {
		if err := Reindex(ctx, db, id, now); !errors.Is(err, ErrNode) {
			t.Fatalf("%s: %v", id, err)
		}
	}
	t.Setenv(JiebaEnv, "1")
	if err := Reindex(ctx, db, "m1", now); !errors.Is(err, ErrNode) {
		t.Fatalf("CJK under the jieba kill switch: %v", err)
	}
}

func TestDeleteFTSMapSyncAndRowidReuse(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	for _, q := range []string{
		`DELETE FROM messages_fts`,
		`CREATE TABLE fts_metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE messages_fts_map (message_id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, fts_rowid INTEGER NOT NULL)`,
		`CREATE INDEX idx_messages_fts_map_thread ON messages_fts_map(thread_id)`,
		`INSERT INTO fts_metadata (key, value) VALUES ('fts_map_v1', '1')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := WriteFTS(ctx, db, "m1", "t1", "alpha one"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFTS(ctx, db, "m1"); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, db, `SELECT message_id FROM messages_fts_map`); got != "" {
		t.Fatalf("expected empty map after DeleteFTS, got %q", got)
	}
	// FTS5 reuses deleted max rowid (1) for m2 in thread t2.
	if err := WriteFTS(ctx, db, "m2", "t2", "beta two"); err != nil {
		t.Fatal(err)
	}
	// Even if a stale rowid entry existed for t1 pointing at rowid 1, a guarded
	// thread delete must never drop t2's reused rowid.
	if _, err := db.Exec(`INSERT INTO messages_fts_map (message_id, thread_id, fts_rowid) VALUES ('stale', 't1', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM messages_fts WHERE rowid IN (SELECT fts_rowid FROM messages_fts_map WHERE thread_id = ?) AND thread_id = ?`, "t1", "t1"); err != nil {
		t.Fatal(err)
	}
	if got := dump(t, db, `SELECT message_id || ':' || thread_id FROM messages_fts`); got != "m2:t2" {
		t.Fatalf("expected m2:t2 preserved, got %q", got)
	}
}
