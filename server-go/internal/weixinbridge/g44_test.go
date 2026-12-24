package weixinbridge

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// g44Rig is a bot over a migrated database, with Node's bridge recorded.
type g44Rig struct {
	db    *sql.DB
	b     *Bot
	mu    sync.Mutex
	calls []string
	empty bool
	said  []string // the text of each deliver
}

func (r *g44Rig) called() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func (r *g44Rig) settings(t *testing.T) *jsonx.Object {
	t.Helper()
	var text string
	if err := r.db.QueryRow(`SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

func newG44Rig(t *testing.T, settings string) *g44Rig {
	t.Helper()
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
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')`, settings); err != nil {
		t.Fatal(err)
	}
	r := &g44Rig{db: db, empty: true}
	read := func(ctx context.Context) (*jsonx.Object, error) {
		var text string
		if err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&text); err != nil {
			return nil, err
		}
		v, err := jsonx.Parse([]byte(text))
		if err != nil {
			return nil, err
		}
		o, _ := jsonx.AsObject(v)
		return o, nil
	}
	s := New(Config{
		DB:       func() *sql.DB { return db },
		Settings: read,
		DataDir:  dataDir,
		Logf:     t.Logf,
		RT: func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
			call := str(body.Val("call"))
			r.mu.Lock()
			r.calls = append(r.calls, call)
			if a, ok := jsonx.AsObject(body.Val("args")); ok && call == "deliver" {
				r.said = append(r.said, str(a.Val("text")))
			}
			r.mu.Unlock()
			var result any
			switch call {
			case "workspace":
				result = obj("workspaceId", "node-ws")
			case "create-thread":
				result = obj("id", "node-thread")
			case "model-choices":
				result = obj("choices", []any{"node:m"})
			}
			return obj("ok", true, "result", result), nil
		},
		PluginsEmpty: func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.empty },
		MutateSettings: func(ctx context.Context, fn func(*jsonx.Object) error) error {
			o, err := read(ctx)
			if err != nil {
				return err
			}
			if err := fn(o); err != nil {
				return err
			}
			_, err = db.ExecContext(ctx, `UPDATE app_settings SET settings_data = ? WHERE id = 'default'`, jsonx.MarshalString(o))
			return err
		},
	})
	r.b = newBot(s, "wx")
	t.Cleanup(r.b.cancel)
	return r
}

// G44: the brain's workspace, create-thread, update-thread, model-choices
// and set-model calls are answered in Go, without Node.
func TestG44ThreadsAndModelInGo(t *testing.T) {
	r := newG44Rig(t, `{"weixin":{"enabled":true,"channelWorkspaceMap":{"u1":"ws1","u3":"gone"}},"chat":{"defaultModel":"p1:a"}}`)
	db, b := r.db, r.b
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at) VALUES ('ws1', '/w', 'W', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}

	// workspace: the bound one; else the default workspace (made once).
	if ws := b.workspaceFor("u1"); ws != "ws1" {
		t.Fatalf("bound workspace %v", ws)
	}
	def, _ := b.workspaceFor("u2").(string)
	if def == "" || def == "ws1" || def == "node-ws" {
		t.Fatalf("default workspace %q", def)
	}
	if ws := b.workspaceFor("u3"); ws != def {
		t.Fatalf("a binding to a deleted workspace: %v", ws)
	}

	// create-thread, then update-thread's title and workspace.
	id, err := b.createThread("Telegram Chat", "p1:a", "ws1", nil)
	if err != nil || id == "" || id == "node-thread" {
		t.Fatalf("create %q %v", id, err)
	}
	var title, model, ws string
	if err := db.QueryRow(`SELECT title, model, workspace_id FROM chat_threads WHERE id = ?`, id).Scan(&title, &model, &ws); err != nil {
		t.Fatal(err)
	}
	if title != "Telegram Chat" || model != "p1:a" || ws != "ws1" {
		t.Fatalf("row %q %q %q", title, model, ws)
	}
	if err := b.updateThread(id, "你好", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.updateThread(id, nil, def); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT title, workspace_id FROM chat_threads WHERE id = ?`, id).Scan(&title, &ws); err != nil {
		t.Fatal(err)
	}
	if title != "你好" || ws != def {
		t.Fatalf("updated %q %q", title, ws)
	}

	// /model: the enabled providers' models, newest provider first.
	for _, p := range [][]any{
		{"p1", `["a","b"]`, 1, "2026-01-01"},
		{"p2", `["c"]`, 1, "2026-02-01"},
		{"off", `["z"]`, 0, "2026-03-01"},
	} {
		if _, err := db.Exec(`INSERT INTO providers (id, name, type, models, api_key, enabled, created_at, updated_at) VALUES (?, ?, 'openai', ?, 'k', ?, ?, ?)`,
			p[0], p[0], p[1], p[2], p[3], p[3]); err != nil {
			t.Fatal(err)
		}
	}
	list, err := b.modelCommand("u1", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "🤖 当前模型: p1:a\n\n1. p2:c\n2. p1:a ✅\n3. p1:b\n\n发送 /model <序号> 切换。"; list != want {
		t.Fatalf("list %q", list)
	}
	if got, err := b.modelCommand("u1", "3"); err != nil || got != "✅ 模型已切换为: p1:b" {
		t.Fatalf("pick %q %v", got, err)
	}
	st := r.settings(t)
	if get(st, "weixin", "defaultModel") != "p1:b" || get(st, "weixin", "channelWorkspaceMap", "u1") != "ws1" || get(st, "weixin", "enabled") != true {
		t.Fatalf("settings %s", jsonx.MarshalString(st))
	}
	if got, _ := b.modelCommand("u1", "c"); got != "✅ 模型已切换为: p2:c" {
		t.Fatalf("by name %q", got)
	}
	if c := r.called(); len(c) != 0 {
		t.Fatalf("Node was asked: %v", c)
	}

	// A plugin provider: /model's choices are Node's.
	r.mu.Lock()
	r.empty = false
	r.mu.Unlock()
	if list, _ := b.modelCommand("u1", ""); !strings.Contains(list, "1. node:m") {
		t.Fatalf("plugin list %q", list)
	}
	if c := r.called(); len(c) != 1 || c[0] != "model-choices" {
		t.Fatalf("calls %v", c)
	}
}

// The fallbacks: a kill switch, the channel kept in Node, and values Go
// does not read the way Node does are Node's calls.
func TestG44Fallbacks(t *testing.T) {
	r := newG44Rig(t, `{"weixin":"on"}`)
	b := r.b

	// weixin is a string: set-model would throw in Node, so Node answers.
	if _, err := r.db.Exec(`INSERT INTO providers (id, name, type, models, api_key, enabled, created_at, updated_at) VALUES ('p', 'p', 'openai', '["m"]', 'k', 1, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if got, err := b.modelCommand("u", "1"); err != nil || got != "✅ 模型已切换为: p:m" {
		t.Fatalf("pick %q %v", got, err)
	}
	if c := r.called(); len(c) != 1 || c[0] != "set-model" {
		t.Fatalf("primitive weixin: %v", c)
	}

	// A model that is not a string: Node's create-thread.
	if id, err := b.createThread("t", 7.0, nil, nil); err != nil || id != "node-thread" {
		t.Fatalf("non-string model %q %v", id, err)
	}

	t.Setenv(EnvNodeThreads, "1")
	if ws := b.workspaceFor("u"); ws != "node-ws" {
		t.Fatalf("kill switch workspace %v", ws)
	}
	if err := b.updateThread("x", "t", nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvNodeThreads, "")
	t.Setenv("ALMA_NODE_CHANNEL_WEIXIN", "1")
	if id, _ := b.createThread("t", nil, nil, nil); id != "node-thread" {
		t.Fatalf("Node channel create %q", id)
	}
	if list, _ := b.modelCommand("u", ""); !strings.Contains(list, "node:m") {
		t.Fatalf("Node channel list %q", list)
	}
	want := []string{"set-model", "create-thread", "workspace", "update-thread", "create-thread", "model-choices"}
	if c := r.called(); strings.Join(c, ",") != strings.Join(want, ",") {
		t.Fatalf("calls %v", c)
	}
}
