package threadshttp

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestUserSaveChildEnv(t *testing.T) {
	env := []string{"A=1", UserSaveEnv + "=1"}
	if got := strings.Join(UserSaveChildEnv(env, true), " "); got != "A=1 "+UserSaveEnv+"=1" {
		t.Fatalf("on: %s", got)
	}
	if got := strings.Join(UserSaveChildEnv(env, false), " "); got != "A=1" {
		t.Fatalf("no Go turns: %s", got)
	}
	for _, k := range []string{"ALMA_NODE_GEN_USER_SAVE", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if got := strings.Join(UserSaveChildEnv(env, true), " "); got != "A=1" {
				t.Fatalf("kill switch: %s", got)
			}
		})
	}
}

func TestSaveTurnUser(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":["a1"]}`)
	message(t, db, "a1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	svc.PersistImages = func(b []byte) ([]byte, bool) { return b, !strings.Contains(string(b), "data:") }
	indexed := true
	var reindexed []string
	svc.Reindex = func(_ context.Context, _ *sql.DB, id string) (bool, error) {
		reindexed = append(reindexed, id)
		return indexed, nil
	}
	var pushed []string
	push := func(_ context.Context, typ string, data any) error {
		pushed = append(pushed, typ+" "+string(jsonx.Marshal(data)))
		return nil
	}
	var held []string
	committed := func(_, id, _ string) { held = append(held, id) }
	frame := func(id, text, replace string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("threadId", "t")
		o.Set("message", `{"id":"`+id+`","role":"user","parts":[{"type":"text","text":"`+text+`"}]}`)
		o.Set("metadata", `{"source":"app","sentAtTimeZone":"unknown"}`)
		if replace != "" {
			o.Set("replaceMessageId", replace)
		}
		o.Set("userParticipation", true)
		return o
	}
	save := func(in *jsonx.Object) string {
		return string(jsonx.Marshal(svc.SaveTurnUser(context.Background(), in, push, committed)))
	}
	path := func() string {
		var meta string
		if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&meta); err != nil {
			t.Fatal(err)
		}
		v, _ := jsonx.Parse([]byte(meta))
		o, _ := jsonx.AsObject(v)
		return string(jsonx.Marshal(o.Val("activePath")))
	}

	if got := save(frame("user-1", "hi", "")); got != `{"ok":true,"id":"t--user-1","broadcast":true}` {
		t.Fatalf("send: %s", got)
	}
	if len(pushed) != 1 || !strings.HasPrefix(pushed[0], `message_added {"id":"t--user-1","threadId":"t","parentId":"a1","slotId":"t--user-1","depth":1,`) ||
		!strings.Contains(pushed[0], `"metadata":{"source":"app","sentAtTimeZone":"unknown","slotId":"t--user-1","depth":1,"versionIndex":0,"versionCount":1}`) {
		t.Fatalf("pushed: %v", pushed)
	}
	if path() != `["a1","t--user-1"]` || strings.Join(held, ",") != "t--user-1" || strings.Join(reindexed, ",") != "t--user-1" {
		t.Fatalf("path %s held %v reindexed %v", path(), held, reindexed)
	}

	// An edit: the target's parent, slot and depth; the old row is a version.
	pushed = nil
	if got := save(frame("user-2", "edited", "t--user-1")); got != `{"ok":true,"id":"t--user-2","broadcast":true}` {
		t.Fatalf("edit: %s", got)
	}
	if len(pushed) != 1 || !strings.HasPrefix(pushed[0], `message_added {"id":"t--user-2","threadId":"t","parentId":"a1","slotId":"t--user-1","depth":1,`) ||
		!strings.Contains(pushed[0], `"versionIndex":1,"versionCount":2}`) {
		t.Fatalf("pushed: %v", pushed)
	}
	if path() != `["a1","t--user-2"]` {
		t.Fatalf("path %s", path())
	}

	// Indexing Node must do: the row is Go's, the broadcast Node's.
	pushed, indexed = nil, false
	if got := save(frame("user-3", "x", "")); got != `{"ok":true,"id":"t--user-3","broadcast":false}` || len(pushed) != 0 {
		t.Fatalf("node index: %s %v", got, pushed)
	}
	indexed = true

	// Nothing written: Node saves the row.
	for _, c := range []struct {
		in   *jsonx.Object
		want string
	}{
		{frame("user-4", "data:image/webp;base64,x", ""), "images"},
		{frame("user-4", "x", "t--none"), "target"},
		{jsonx.NewObject(), "frame"},
	} {
		if got := save(c.in); got != `{"ok":false,"fallback":"`+c.want+`"}` {
			t.Errorf("%s: %s", c.want, got)
		}
	}
	if got := save(frame("user-3", "again", "")); !strings.HasPrefix(got, `{"ok":false,"fallback":"insert: `) {
		t.Errorf("duplicate: %s", got)
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM chat_messages WHERE id = 't--user-4'`).Scan(&n)
	if n != 0 {
		t.Fatal("a fallback wrote a row")
	}
	svc.PersistImages = nil
	if got := save(frame("user-5", "x", "")); got != `{"ok":false,"fallback":"off"}` {
		t.Fatalf("off: %s", got)
	}
}

func TestSaveTurnUserNilCommitted(t *testing.T) {
	db, _, svc := setupB26(t)
	thread(t, db, "t", "T", `{"activePath":[]}`)
	svc.PersistImages = func(b []byte) ([]byte, bool) { return b, true }
	svc.Reindex = func(context.Context, *sql.DB, string) (bool, error) { return true, nil }
	var pushed int
	push := func(context.Context, string, any) error {
		pushed++
		return nil
	}
	in := jsonx.NewObject()
	in.Set("threadId", "t")
	in.Set("message", `{"id":"u1","role":"user","parts":[{"type":"text","text":"hi room"}]}`)
	in.Set("metadata", `{}`)
	in.Set("userParticipation", true)
	out := svc.SaveTurnUser(context.Background(), in, push, nil)
	if out.Val("ok") != true || out.Val("broadcast") != true || out.Val("id") != "t--u1" {
		t.Fatalf("unexpected output: %s", jsonx.Marshal(out))
	}
	if pushed != 1 {
		t.Fatalf("pushed = %d, want 1", pushed)
	}
}
