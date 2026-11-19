package personal

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestNodeHostThreadReads(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]any{
		{"obj", "Hi", `{"b":1,"title":"old","2":true,"1":[1],"personalRun":{"id":"r"}}`},
		{"nullcol", "N", nil},
		{"nulljson", "J", `null`},
		{"num", "X", `5`},
		{"str", "S", `"ab"`},
		{"arr", "A", `[1]`},
		{"bad", "B", `{`},
		{"notitle", nil, `{"a":1}`},
	} {
		if _, err := db.Exec(`INSERT INTO chat_threads (id, title, metadata) VALUES (?, ?, ?)`, r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	h := &NodeHost{
		DB: func() *sql.DB { return db },
		Call: func(_ context.Context, body any, _ bool) (any, error) {
			o := body.(*jsonx.Object)
			asked = append(asked, o.Val("op").(string)+" "+o.Val("threadId").(string))
			r := jsonx.NewObject()
			r.Set("node", true)
			return r, nil
		},
	}
	ctx := context.Background()
	for id, want := range map[string]string{
		"obj":      `{"1":[1],"2":true,"b":1,"title":"Hi","personalRun":{"id":"r"}}`,
		"nullcol":  `{"title":"N"}`,
		"nulljson": `{"title":"J"}`,
		"num":      `{"title":"X"}`,
		"notitle":  `{"a":1,"title":null}`,
		"str":      `{"node":true}`,
		"arr":      `{"node":true}`,
		"bad":      `{"node":true}`,
	} {
		if got := jsonx.MarshalString(h.ThreadMetadata(ctx, id)); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
		if !h.ThreadExists(ctx, id) {
			t.Errorf("%s: not found", id)
		}
	}
	if h.ThreadMetadata(ctx, "gone") != nil || h.ThreadExists(ctx, "gone") {
		t.Error("gone found")
	}
	if len(asked) != 3 {
		t.Fatalf("asked Node: %v", asked)
	}
	asked = nil
	t.Setenv(ThreadReadsEnv, "1")
	h.ThreadExists(ctx, "obj")
	h.ThreadMetadata(ctx, "obj")
	if len(asked) != 2 {
		t.Fatalf("kill switch: %v", asked)
	}
}
