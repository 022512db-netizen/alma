package telegrambridge

import (
	"context"
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// G41b: 'strip-item-ids' and 'image-parts' are done here, not by Node's
// MessageBridge.
func TestG41bStripItemIDsAndImageParts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "alma.db")
	if _, err := schema.Migrate(context.Background(), dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, th := range []string{"t1", "t2"} {
		if _, err := db.Exec(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES (?, 'T', 'c', 'u')`, th); err != nil {
			t.Fatal(err)
		}
	}
	add := func(thread, uiID, ts, msg string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, ?, ?, 'c', 'u')`, thread+"--"+uiID, thread, msg, ts); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(id string) string {
		t.Helper()
		var s string
		if err := db.QueryRow(`SELECT message FROM chat_messages WHERE id = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	m1 := `{"id":"m1","role":"user","parts":[{"type":"text","text":"hello there","providerMetadata":{"openai":{"itemId":"rs_1","x":1},"other":"s"}}]}`
	m2 := `{"id":"m2","role":"assistant","parts":[{"type":"text","text":"hi","providerOptions":{"openai":{"itemId":"msg_2"}},"providerMetadata":{"openai":{"itemId":""}}}]}`
	m3 := `{"id":"m3","role":"assistant","parts":[{"type":"text","text":"plain"}]}`
	m4 := `{"id":"m4","role":"user","parts":[]}`
	add("t1", "m1", "1", m1)
	add("t1", "m2", "2", m2)
	add("t1", "m3", "3", m3)
	add("t1", "m4", "4", m4)

	rig := &ownedRig{settings: `{"telegram":{"enabled":true,"botToken":"tok1"}}`}
	cfg := rig.cfg(t, &rtLog{}, &sendRec{reply: func(string) (any, error) { return parsed(t, `{"ok":true,"result":true}`), nil }})
	cfg.DB = func() *sql.DB { return db }
	cfg.DataDir = dataDir
	s := New(cfg)
	defer s.Close()
	s.Boot()
	b := s.owned()
	if b == nil {
		t.Fatal("no owned bot")
	}

	v, err := b.stripItemIDs("t1")
	if err != nil || jsonx.MarshalString(v) != `{"lastAssistantId":"t1--m3"}` {
		t.Fatalf("strip %s %v", jsonx.MarshalString(v), err)
	}
	if got, want := stored("t1--m1"), `{"id":"m1","role":"user","parts":[{"type":"text","text":"hello there","providerMetadata":{"openai":{"x":1},"other":"s"}}]}`; got != want {
		t.Fatalf("m1 %s", got)
	}
	if got, want := stored("t1--m2"), `{"id":"m2","role":"assistant","parts":[{"type":"text","text":"hi","providerOptions":{"openai":{}},"providerMetadata":{"openai":{"itemId":""}}}]}`; got != want {
		t.Fatalf("m2 %s", got)
	}
	if stored("t1--m3") != m3 || stored("t1--m4") != m4 {
		t.Fatal("untouched rows changed")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM messages_fts WHERE message_id IN ('t1--m1', 't1--m2')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("fts rows %d %v", n, err)
	}

	// Nothing to strip and no assistant: null.
	if v, err := b.stripItemIDs("t2"); err != nil || jsonx.MarshalString(v) != `{"lastAssistantId":null}` {
		t.Fatalf("empty %s %v", jsonx.MarshalString(v), err)
	}

	// Node's call wherever its read or write would differ; nothing written.
	for i, m := range []string{
		`{"id":"a","role":"assistant","parts":[{"type":"file","mediaType":"image/png","url":"data:image/png;base64,QQ=="},{"type":"text","providerMetadata":{"o":{"itemId":"i"}}}]}`,
		`{"id":"other","role":"assistant","parts":[{"type":"text","providerMetadata":{"o":{"itemId":"i"}}}]}`,
		`{"id":"a","role":"assistant","parts":[null]}`,
		`{"id":"a","role":"assistant","parts":{"x":1}}`,
	} {
		if _, err := db.Exec(`DELETE FROM chat_messages WHERE thread_id = 't2'`); err != nil {
			t.Fatal(err)
		}
		id := "t2--a"
		if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, 't2', 0, ?, '1', 'c', 'u')`, id, m); err != nil {
			t.Fatal(err)
		}
		if _, _, err := threadshttp.StripStaleItemIDs(context.Background(), db, "t2"); err == nil {
			t.Fatalf("case %d: no defer", i)
		}
		if stored(id) != m {
			t.Fatalf("case %d: written %s", i, stored(id))
		}
	}

	// image-parts: each readable image as a data URL part.
	dir := t.TempDir()
	png := filepath.Join(dir, "a.PNG")
	_ = os.WriteFile(png, []byte("PNGDATA"), 0o644)
	jpg := filepath.Join(dir, "b")
	_ = os.WriteFile(jpg, []byte("J"), 0o644)
	got := jsonx.MarshalString(b.imageParts([]string{png, filepath.Join(dir, "missing.webp"), jpg}))
	want := `[{"type":"file","url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte("PNGDATA")) + `","mediaType":"image/png"},{"type":"file","url":"data:image/jpeg;base64,Sg==","mediaType":"image/jpeg"}]`
	if got != want {
		t.Fatalf("image parts %s", got)
	}
	if got := jsonx.MarshalString(b.imageParts(nil)); got != `[]` {
		t.Fatalf("no paths %s", got)
	}
}

// G42: 'fresh-thread' (the string-too-long recovery's new thread) is done
// here, not by Node's MessageBridge.
func TestG42FreshThread(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "alma.db")
	if _, err := schema.Migrate(context.Background(), dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads (id, title, model, created_at, updated_at) VALUES ('t1', 'Old talk', 'p:m', 'c', 'u'), ('t2', '', NULL, 'c', 'u')`)
	exec(`INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at) VALUES
		('a', 'discord', '42', '5', 't1', 1, 'c', 'u'),
		('b', 'telegram', '42', '5', 't1', 1, 'c', 'u'),
		('c', 'telegram', '42', '', 't2', 1, 'c', 'u')`)

	var clues []string
	rig := &ownedRig{settings: `{"telegram":{"enabled":true,"botToken":"tok1"}}`}
	cfg := rig.cfg(t, &rtLog{}, &sendRec{reply: func(string) (any, error) { return parsed(t, `{"ok":true,"result":true}`), nil }})
	cfg.DB = func() *sql.DB { return db }
	cfg.DataDir = dataDir
	cfg.TimeClues = func(_ context.Context, id string) error { clues = append(clues, id); return nil }
	s := New(cfg)
	defer s.Close()
	s.Boot()
	b := s.owned()
	if b == nil {
		t.Fatal("no owned bot")
	}
	one := func(q string, args ...any) string {
		t.Helper()
		var v sql.NullString
		if err := db.QueryRow(q, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return v.String
	}

	v, err := b.freshThread("t1", 42, "retry me")
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	newID, _ := o.Val("threadId").(string)
	if newID == "" || newID == "t1" || o.Val("model") != "p:m" {
		t.Fatalf("fresh %s", jsonx.MarshalString(v))
	}
	if got := one(`SELECT title || '|' || model FROM chat_threads WHERE id = ?`, newID); got != "Old talk|p:m" {
		t.Fatalf("thread %s", got)
	}
	if got := one(`SELECT group_concat(platform || ':' || thread_id || ':' || is_active, ',') FROM (SELECT * FROM channel_mappings WHERE external_chat_id = '42' AND external_user_id = '5' ORDER BY platform, thread_id = 't1' DESC)`); got != "discord:t1:1,telegram:t1:0,telegram:"+newID+":1" {
		t.Fatalf("mappings %s", got)
	}
	msgID := one(`SELECT id FROM chat_messages WHERE thread_id = ?`, newID)
	uiID := msgID[len(newID)+2:]
	if got := one(`SELECT message FROM chat_messages WHERE id = ?`, msgID); got != `{"id":"`+uiID+`","role":"user","parts":[{"type":"text","text":"retry me"}]}` || len(uiID) < 5 || uiID[:4] != "msg-" {
		t.Fatalf("message %s", got)
	}
	meta := one(`SELECT metadata FROM chat_threads WHERE id = ?`, newID)
	mo, _ := jsonx.Parse([]byte(meta))
	if jsonx.MarshalString(get(mo, "activePath")) != `["`+msgID+`"]` || get(get(mo, "chronology"), "coverage") != "observed-since-update" {
		t.Fatalf("thread metadata %s", meta)
	}
	if one(`SELECT count(*) FROM messages_fts WHERE message_id = ?`, msgID) != "1" || len(clues) != 1 || clues[0] != msgID {
		t.Fatalf("index / clues %v", clues)
	}

	// No text: no message; no title or model: the recovered default, null.
	v, err = b.freshThread("t2", 42, "")
	if err != nil {
		t.Fatal(err)
	}
	o, _ = jsonx.AsObject(v)
	id2, _ := o.Val("threadId").(string)
	if id2 == "" || o.Val("model") != nil || one(`SELECT title FROM chat_threads WHERE id = ?`, id2) != "Chat (recovered)" ||
		one(`SELECT count(*) FROM chat_messages WHERE thread_id = ?`, id2) != "0" ||
		one(`SELECT thread_id FROM channel_mappings WHERE external_chat_id = '42' AND external_user_id = '' AND is_active = 1`) != id2 {
		t.Fatalf("no text %s", jsonx.MarshalString(v))
	}

	// No active Telegram mapping of the chat: Node's error.
	if _, err := b.freshThread("t1", 43, "x"); err == nil || err.Error() != "No active Telegram mapping for this generation" {
		t.Fatalf("no mapping %v", err)
	}

	// No time clues reader: Node's call, nothing written here.
	before := one(`SELECT count(*) FROM chat_threads`)
	s.cfg.TimeClues = nil
	if _, err := b.freshThread(newID, 42, "x"); err != nil {
		t.Fatal(err)
	}
	if one(`SELECT count(*) FROM chat_threads`) != before {
		t.Fatal("thread created without a time clues reader")
	}
}
