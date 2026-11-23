package telegrambridge

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// G13f: the /model picker from the providers table while no plugin
// provider is registered; Node's otherwise.
func TestPickerG13f(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT NOT NULL, models TEXT NOT NULL DEFAULT '[]', enabled INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL);
INSERT INTO providers VALUES ('a', 'Alpha', '["m1","m2"]', 1, '2026-01-01'), ('b', 'Beta', '"[\"x\"]"', 1, '2026-02-01'),
 ('c', 'Off', '[]', 0, '2026-03-01'), ('d', 'Odd', '{"k":1}', 1, '2025-01-01')`); err != nil {
		t.Fatal(err)
	}
	empty := true
	stored := obj("chat", obj("defaultModel", "z"))
	rt := 0
	s := New(Config{Logf: func(string, ...any) {}, DB: func() *sql.DB { return db },
		PluginsEmpty: func() bool { return empty },
		MutateSettings: func(_ context.Context, fn func(*jsonx.Object) error) error { return fn(stored) },
		RT: func(context.Context, *jsonx.Object) (*jsonx.Object, error) {
			rt++
			return obj("ok", true, "result", "node"), nil
		}})
	b := newBot(s, "p")
	call := func(name string, args *jsonx.Object) string {
		t.Helper()
		v, err := b.pickerCall(name, args)
		if err != nil {
			t.Fatal(err)
		}
		return string(jsonx.Marshal(v))
	}
	if got := call("picker-providers", nil); got != `[[{"text":"📦 Beta","callback_data":"mp:b"}],[{"text":"📦 Alpha","callback_data":"mp:a"}],[{"text":"📦 Odd","callback_data":"mp:d"}]]` {
		t.Fatalf("providers %s", got)
	}
	for id, want := range map[string]string{"a": `{"name":"Alpha","enabledModels":["m1","m2"]}`, "b": `{"name":"Beta","enabledModels":["x"]}`,
		"c": `{"name":"Off","enabledModels":[]}`, "d": `{"name":"Odd","enabledModels":[]}`, "zz": "null", "plugin:codex": "null"} {
		if got := call("picker-provider", obj("providerId", id)); got != want {
			t.Errorf("%s: %s", id, got)
		}
	}
	call("set-default-model", obj("model", "a:m2"))
	if got := string(jsonx.Marshal(stored)); got != `{"chat":{"defaultModel":"z"},"telegram":{"defaultModel":"a:m2"}}` {
		t.Fatalf("settings %s", got)
	}
	stored.Set("telegram", "on")
	if call("set-default-model", obj("model", "a:m1")) != `"node"` {
		t.Fatal("a primitive telegram: Go's")
	}
	if rt != 1 {
		t.Fatalf("%d calls to Node", rt)
	}
	// A bad models column, a plugin provider, the kill switches: Node's.
	db.Exec(`INSERT INTO providers VALUES ('e', 'Bad', 'nope', 1, '2027-01-01')`)
	if call("picker-providers", nil) != `"node"` || call("picker-provider", obj("providerId", "e")) != `"node"` {
		t.Fatal("a bad models column: Go's")
	}
	db.Exec(`DELETE FROM providers WHERE id = 'e'`)
	empty = false
	if call("picker-providers", nil) != `"node"` {
		t.Fatal("a plugin provider: Go's")
	}
	empty = true
	for _, env := range []string{EnvNodePicker, "ALMA_NODE_CHANNEL_TELEGRAM", "ALMA_NODE_GEN_OWNER"} {
		t.Setenv(env, "1")
		if call("picker-provider", obj("providerId", "a")) != `"node"` {
			t.Fatalf("%s: Go's", env)
		}
		t.Setenv(env, "")
	}
}
