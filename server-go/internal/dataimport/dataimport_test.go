package dataimport

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The columns of Node's tables (electron/database-schema.ts) the import
// writes, with their NOT NULL constraints.
const schema = `
CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, models TEXT NOT NULL, available_models TEXT NOT NULL DEFAULT '[]',
  api_key TEXT NOT NULL, base_url TEXT, api_version TEXT, is_response_api INTEGER DEFAULT 0, use_max_completion_tokens INTEGER DEFAULT 0,
  custom_headers TEXT, image_generation_mode TEXT DEFAULT 'sync', api_format TEXT, acp_command TEXT, acp_args TEXT, acp_mcp_server_ids TEXT,
  acp_auth_method_id TEXT, acp_api_provider_id TEXT, acp_model_mapping TEXT, copilot_account_id TEXT, icon TEXT,
  enabled INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL, name TEXT NOT NULL, icon TEXT, remote_host_id TEXT,
  is_temporary INTEGER NOT NULL DEFAULT 0, show_in_list INTEGER NOT NULL DEFAULT 1, is_session INTEGER NOT NULL DEFAULT 0,
  is_worktree INTEGER NOT NULL DEFAULT 0, parent_workspace_id TEXT, worktree_branch TEXT, auto_worktree INTEGER NOT NULL DEFAULT 0,
  auto_worktree_base_branch TEXT, pr_number INTEGER, pr_url TEXT, pr_state TEXT, pr_base_branch TEXT, pinned_references TEXT,
  project_card TEXT, project_config TEXT, archived_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE prompt_apps (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT, icon TEXT, prompt_template TEXT NOT NULL,
  placeholders TEXT NOT NULL DEFAULT '[]', model TEXT, tools TEXT, reasoning_effort TEXT, expects_image_result INTEGER NOT NULL DEFAULT 0,
  is_incognito INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1, shortcut TEXT, window_width INTEGER, window_height INTEGER,
  font_size INTEGER, sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE prompts (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, content TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE reference_links (from_uri TEXT NOT NULL, to_uri TEXT NOT NULL, source TEXT NOT NULL);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
  prompt_app_id TEXT REFERENCES prompt_apps(id) ON DELETE SET NULL, workspace_id TEXT REFERENCES workspaces(id) ON DELETE SET NULL,
  artifact_workspace_id TEXT REFERENCES workspaces(id) ON DELETE SET NULL, is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0,
  is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER, sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0,
  enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT, reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT,
  metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE, parent_id TEXT,
  slot_id TEXT, depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL,
  metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE mcp_servers (id TEXT PRIMARY KEY, registry_id TEXT, name TEXT NOT NULL, description TEXT, config TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1, status TEXT NOT NULL DEFAULT 'disconnected', last_error TEXT, installed_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE custom_themes (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL, type TEXT NOT NULL,
  base_30 TEXT NOT NULL, base_16 TEXT NOT NULL, based_on TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE app_settings (id TEXT PRIMARY KEY DEFAULT 'default', settings_data TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
`

const now = "2026-11-10T00:00:00.000Z"

func setup(t *testing.T) (*router.Registry, *sql.DB) {
	t.Helper()
	db := routetest.DB(t, schema)
	r := router.New("")
	s := &service{db: func() *sql.DB { return db }, now: func() string { return now }}
	r.Handle("POST", "/api/data/import", Group, true, s.importAll)
	return r, db
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// rows dumps a query as "a|b|c" lines (NULL as <nil>).
func rows(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	rs, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	var out []string
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			switch x := v.(type) {
			case nil:
				parts[i] = "<nil>"
			case []byte:
				parts[i] = string(x)
			case string:
				parts[i] = x
			default:
				parts[i] = fmt.Sprint(x)
			}
		}
		out = append(out, strings.Join(parts, "|"))
	}
	return strings.Join(out, "\n")
}

func TestImportBadRequests(t *testing.T) {
	r, _ := setup(t)
	for _, body := range []string{"", `{}`, `{"data":0}`, `{"data":""}`, `{"data":null}`} {
		got := routetest.Obj(t, r, "POST", "/api/data/import", body, 400)
		if s := jsonx.MarshalString(got); s != `{"error":"Invalid import data format"}` {
			t.Fatalf("%s: %s", body, s)
		}
	}
	// A truthy non-object data: nothing to import.
	got := routetest.Obj(t, r, "POST", "/api/data/import", `{"data":"x"}`, 200)
	want := `{"success":true,"message":"Data imported successfully","results":{"providers":{"imported":0,"skipped":0},"threads":{"imported":0,"skipped":0},"promptApps":{"imported":0,"skipped":0},"prompts":{"imported":0,"skipped":0},"workspaces":{"imported":0,"skipped":0},"mcpServers":{"imported":0,"skipped":0},"skills":{"imported":0,"skipped":0},"customThemes":{"imported":0,"skipped":0},"memories":{"imported":0,"skipped":0},"settings":{"imported":false}}}`
	if s := jsonx.MarshalString(got); s != want {
		t.Fatalf("got %s", s)
	}
}

func TestImportDefers(t *testing.T) {
	r, db := setup(t)
	for _, body := range []string{
		`[1]`,
		`{"data":{"providers":[null]}}`,
		`{"data":{"prompts":[5]}}`,
		`{"data":{"prompts":[{"id":""}]}}`,
		`{"data":{"prompts":[{"id":7}]}}`,
		`{"data":{"prompts":[{"id":"p","name":3,"content":"x"}]}}`,
		`{"data":{"prompts":[{"id":"p","name":"n","content":"see [x](alma://thread/t)"}]}}`,
		`{"data":{"prompts":[{"id":"p","name":"n","content":"x","sortOrder":1.5}]}}`,
		`{"data":{"promptApps":[{"id":"a","name":"n","promptTemplate":"t","model":true}]}}`,
		`{"data":{"threads":[{"id":"t","title":"x","messages":[null]}]}}`,
		`{"data":{"threads":[{"id":"t","title":"x","messages":[{"role":"user"}]}]}}`,
		`{"data":{"threads":[{"id":"t","title":"x","messages":[{"id":"m","_depth":"2"}]}]}}`,
		`{"data":{"memories":[{"id":"m","content":"c"}]}}`,
		`{"data":{"settings":[1]}}`,
		`{"data":{"settings":"abc"}}`,
		`{"data":{"settings":{"__proto__":{}}}}`,
		`{"data":{"prompts":[{"id":"p","name":"\ud800","content":"x"}]}}`,
	} {
		if _, err := routetest.Do(t, r, "POST", "/api/data/import", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v, want a defer", body, err)
		}
	}
	// A defer met half-way rolls back what came before it.
	exec(t, db, `INSERT INTO app_settings VALUES ('default', '{"a":"\ud800"}', 'c', 'u')`)
	body := `{"data":{"prompts":[{"id":"p1","name":"n","content":"x"}],"settings":{"b":1}}}`
	if _, err := routetest.Do(t, r, "POST", "/api/data/import", body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("lone surrogate in the stored settings: %v", err)
	}
	if got := rows(t, db, `SELECT id FROM prompts`); got != "" {
		t.Fatalf("rolled back: %q", got)
	}
}

func TestImportAll(t *testing.T) {
	r, db := setup(t)
	exec(t, db, `INSERT INTO providers (id, name, type, models, api_key, created_at, updated_at) VALUES ('pv-old', 'Old', 'openai', '[]', 'k', 'c', 'u')`)
	exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('t-empty', 'Empty', 'c', 'u')`)
	exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('t-full', 'Full', 'c', 'u')`)
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('m-old', 't-full', '{}', 'ts', 'c', 'u')`)
	exec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('t-bad', 'Bad', '{oops', 'c', 'u')`)
	exec(t, db, `INSERT INTO app_settings VALUES ('default', '{"theme":"dark","2":"two","keep":1}', 'c', 'u')`)
	exec(t, db, `INSERT INTO reference_links VALUES ('alma://prompt/pr-1', 'alma://thread/x', 'body'), ('alma://prompt/pr-1', 'alma://thread/y', 'pin')`)

	body := `{"version":1,"data":{
	"providers":[
	  {"id":"pv-1","name":"One","type":"anthropic","apiKey":"***REDACTED***","baseURL":"","models":[{"id":"a"},"b","a",{"id":""}],"enabled":false},
	  {"id":"pv-2","name":"Two","type":"custom","apiKey":"sk","baseURL":"https://x","enabled":null},
	  {"id":"pv-3","name":"Three","type":"openai"},
	  {"id":"pv-old","name":"Again","type":"openai"},
	  {"id":"pv-noname","type":"openai"}
	],
	"workspaces":[
	  {"id":"ws-1","name":"W","path":"/w","showInList":true,"createdAt":"wc"},
	  {"id":"ws-2","name":"Hidden","path":"/h"},
	  {"id":"ws-nopath","name":"N"}
	],
	"promptApps":[{"id":"pa-1","name":"App","promptTemplate":"T {{x}}","description":"","sortOrder":4,"shortcut":"Cmd+1","placeholders":null}],
	"prompts":[{"id":"pr-1","name":"commit","content":"write it"},{"id":"pr-2","name":"commit","content":"dup name"}],
	"threads":[
	  {"id":"t-new","title":"New","promptAppId":"pa-1","workspaceId":"ws-1","artifactWorkspaceId":"ws-2","enableArtifacts":1,"metadata":{"k":2},"createdAt":"tc",
	   "messages":[
	     {"id":"m-1","role":"user","parts":[],"_parentId":"","_depth":0,"_metadata":[1],"createdAt":"mc"},
	     {"_dbId":"m-2","id":"ui-2","role":"assistant","_parentId":"m-1","_slotId":"s","_depth":1,"_metadata":"x","_createdAt":"m2c"},
	     {"id":"m-old","role":"user","_metadata":{"z":1}}
	   ]},
	  {"id":"t-empty","title":"ignored","messages":[{"id":"m-3"}]},
	  {"id":"t-full","title":"ignored","messages":[{"id":"m-4"}]},
	  {"id":"t-bad","title":"ignored","messages":[{"id":"m-5"}]},
	  {"id":"t-badws","title":"FK","workspaceId":"nope","messages":[{"id":"m-6"}]},
	  {"id":"t-nomsgs","title":"No messages","metadata":"s"}
	],
	"mcpServers":[
	  {"id":"mcp-1","name":"M","config":{"command":"x"},"enabled":0},
	  {"id":"mcp-2","name":"NoConfig"},
	  {"id":"mcp-3","name":"Falsy","config":false,"registryId":"r"}
	],
	"customThemes":[{"id":"th-1","name":"mine","base30":{"a":1},"base16":{"b":2}},{"id":"th-2","name":"mine","displayName":"D","type":"light","base30":{},"base16":{}}],
	"memories":[],
	"settings":{"keep":2,"1":"one","new":[true]}
	}}`
	got := routetest.Obj(t, r, "POST", "/api/data/import", body, 200)
	want := `{"success":true,"message":"Data imported successfully","results":{"providers":{"imported":3,"skipped":2},"threads":{"imported":2,"skipped":4},"promptApps":{"imported":1,"skipped":0},"prompts":{"imported":1,"skipped":1},"workspaces":{"imported":2,"skipped":1},"mcpServers":{"imported":2,"skipped":1},"skills":{"imported":0,"skipped":0},"customThemes":{"imported":1,"skipped":1},"memories":{"imported":0,"skipped":0},"settings":{"imported":true}}}`
	if s := jsonx.MarshalString(got); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
	for _, c := range []struct{ q, want string }{
		{`SELECT id, name, models, api_key, base_url, enabled, created_at, updated_at FROM providers ORDER BY id`,
			"pv-1|One|[\"a\",\"b\"]||<nil>|0|" + now + "|" + now + "\npv-2|Two|[]|sk|https://x|1|" + now + "|" + now +
				"\npv-3|Three|[]||<nil>|1|" + now + "|" + now + "\npv-old|Old|[]|k|<nil>|1|c|u"},
		{`SELECT id, name, path, is_temporary, show_in_list, created_at, updated_at FROM workspaces ORDER BY id`,
			"ws-1|W|/w|0|1|wc|" + now + "\nws-2|Hidden|/h|1|0|" + now + "|" + now},
		{`SELECT id, description, placeholders, sort_order, shortcut, enabled FROM prompt_apps`, "pa-1|<nil>|[]|4|Cmd+1|1"},
		{`SELECT id, sort_order FROM prompts`, "pr-1|0"},
		{`SELECT from_uri, source FROM reference_links`, "alma://prompt/pr-1|pin"},
		{`SELECT id, title, prompt_app_id, workspace_id, artifact_workspace_id, enable_artifacts, reasoning_effort, metadata, created_at, updated_at FROM chat_threads ORDER BY id`,
			"t-bad|Bad|<nil>|<nil>|<nil>|0|medium|{oops|c|u\nt-empty|Empty|<nil>|<nil>|<nil>|0|medium|{}|c|u\nt-full|Full|<nil>|<nil>|<nil>|0|medium|{}|c|u" +
				"\nt-new|New|<nil>|ws-1|<nil>|1|medium|{\"k\":2}|tc|" + now + "\nt-nomsgs|No messages|<nil>|<nil>|<nil>|0|medium|\"s\"|" + now + "|" + now},
		{`SELECT id, thread_id, parent_id, slot_id, depth, message, timestamp, metadata, created_at, updated_at FROM chat_messages ORDER BY id`,
			"m-1|t-new|<nil>|<nil>|0|{\"id\":\"m-1\",\"role\":\"user\",\"parts\":[],\"_parentId\":\"\",\"_depth\":0,\"_metadata\":[1],\"createdAt\":\"mc\"}|mc|[1]|mc|mc" +
				"\nm-2|t-new|m-1|s|1|{\"_dbId\":\"m-2\",\"id\":\"ui-2\",\"role\":\"assistant\",\"_parentId\":\"m-1\",\"_slotId\":\"s\",\"_depth\":1,\"_metadata\":\"x\",\"_createdAt\":\"m2c\"}|m2c|{}|m2c|m2c" +
				"\nm-3|t-empty|<nil>|<nil>|0|{\"id\":\"m-3\"}|" + now + "|{}|" + now + "|" + now +
				// m-old moves its content, keeps its thread, timestamp and created_at.
				"\nm-old|t-full|<nil>|<nil>|0|{\"id\":\"m-old\",\"role\":\"user\",\"_metadata\":{\"z\":1}}|ts|{\"z\":1}|c|" + now},
		{`SELECT id, registry_id, config, enabled, status FROM mcp_servers ORDER BY id`, "mcp-1|<nil>|{\"command\":\"x\"}|0|disconnected\nmcp-3|r|false|1|disconnected"},
		{`SELECT id, name, display_name, type, base_30, base_16 FROM custom_themes`, "th-1|mine|mine|dark|{\"a\":1}|{\"b\":2}"},
		{`SELECT settings_data, created_at, updated_at FROM app_settings`, `{"1":"one","2":"two","theme":"dark","keep":2,"new":[true]}|c|` + now},
	} {
		if g := rows(t, db, c.q); g != c.want {
			t.Errorf("%s\n got  %s\n want %s", c.q, g, c.want)
		}
	}
}

func TestImportSettingsFresh(t *testing.T) {
	r, db := setup(t)
	got := routetest.Obj(t, r, "POST", "/api/data/import", `{"data":{"settings":{"a":1}}}`, 200)
	if s := jsonx.MarshalString(got.Val("results").(*jsonx.Object).Val("settings")); s != `{"imported":true}` {
		t.Fatal(s)
	}
	if g := rows(t, db, `SELECT id, settings_data, created_at FROM app_settings`); g != "default|{\"a\":1}|"+now {
		t.Fatal(g)
	}
	// Stored settings JSON.parse throws on: Node's catch, imported stays false.
	exec(t, db, `UPDATE app_settings SET settings_data = '{bad'`)
	got = routetest.Obj(t, r, "POST", "/api/data/import", `{"data":{"settings":{"a":2}}}`, 200)
	if s := jsonx.MarshalString(got.Val("results").(*jsonx.Object).Val("settings")); s != `{"imported":false}` {
		t.Fatal(s)
	}
}

// A backup's relay pairing never comes along (Discord: Freedom): this
// computer keeps its own code, or gets a fresh one.
func TestImportSettingsRelayPairing(t *testing.T) {
	r, db := setup(t)
	old := newConnectCode
	newConnectCode = func() string { return "fresh" }
	t.Cleanup(func() { newConnectCode = old })
	routetest.Obj(t, r, "POST", "/api/data/import",
		`{"data":{"settings":{"mobileRelay":{"enabled":true,"connectCode":"theirs","retiredCodes":["x"],"serverUrl":"https://r"}}}}`, 200)
	if g := rows(t, db, `SELECT settings_data FROM app_settings`); g != `{"mobileRelay":{"enabled":true,"connectCode":"fresh","serverUrl":"https://r"}}` {
		t.Fatal(g)
	}
	exec(t, db, `UPDATE app_settings SET settings_data = '{"mobileRelay":{"enabled":false,"connectCode":"mine","retiredCodes":["m"]},"a":1}'`)
	routetest.Obj(t, r, "POST", "/api/data/import",
		`{"data":{"settings":{"mobileRelay":{"enabled":true,"connectCode":"theirs","serverUrl":"https://r"}}}}`, 200)
	if g := rows(t, db, `SELECT settings_data FROM app_settings`); g != `{"mobileRelay":{"enabled":true,"connectCode":"mine","serverUrl":"https://r","retiredCodes":["m"]},"a":1}` {
		t.Fatal(g)
	}
}
