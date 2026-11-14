//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// B35: POST /api/data/import, byte for byte, and the rows it writes. Seeded
// (ids ct-b35-imp-*): a provider, threads with no messages, with one, and
// with metadata JSON.parse throws on, a body reference of the prompt the
// import brings in. The import covers every section: redacted keys, model
// lists, NOT NULL and UNIQUE failures, a foreign key to a missing
// workspace, message upserts that move another thread's message, settings
// merged over the stored ones. A null record is Node's 500 halfway through,
// and memories are Node's (Go defers both). Timestamps the request stamps
// read <NOW>.
var b35ISO = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)

func TestCtDataImportB35(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	start := time.Now().UTC().Add(-time.Second).Format("2006-01-02T15:04:05.000Z")
	const p = "ct-b35-imp-"
	var origSettings, origUpdated sql.NullString
	if err := db.QueryRow(`SELECT settings_data, updated_at FROM app_settings WHERE id = 'default'`).Scan(&origSettings, &origUpdated); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	cleanup := func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE id LIKE '`+p+`%' OR thread_id LIKE '`+p+`%'`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id LIKE '`+p+`%'`)
		for _, tb := range []string{"providers", "workspaces", "prompt_apps", "prompts", "mcp_servers", "custom_themes"} {
			ctExec(t, db, `DELETE FROM `+tb+` WHERE id LIKE '`+p+`%'`)
		}
		ctExec(t, db, `DELETE FROM reference_links WHERE from_uri LIKE 'alma://prompt/`+p+`%'`)
		if origSettings.Valid {
			ctExec(t, db, `UPDATE app_settings SET settings_data = ?, updated_at = ? WHERE id = 'default'`, origSettings.String, origUpdated.String)
		} else {
			ctExec(t, db, `DELETE FROM app_settings WHERE id = 'default'`)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	const at = "2026-03-01T00:00:00.000Z"
	ctExec(t, db, `INSERT INTO providers (id, name, type, models, api_key, created_at, updated_at) VALUES (?, 'Old', 'openai', '[]', 'k', ?, ?)`, p+"pv-old", at, at)
	for _, th := range []struct{ id, meta string }{{"t-empty", "{}"}, {"t-full", "{}"}, {"t-bad", "{oops"}} {
		ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, p+th.id, "B35 "+th.id, th.meta, at, at)
	}
	ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, depth, message, timestamp, created_at, updated_at) VALUES (?, ?, 0, '{"id":"old"}', ?, ?, ?)`, p+"m-old", p+"t-full", at, at, at)
	ctExec(t, db, `INSERT INTO reference_links (from_uri, to_uri, to_kind, source, created_at) VALUES (?, 'alma://thread/x', 'thread', 'body', ?), (?, 'alma://thread/y', 'thread', 'message', ?)`,
		"alma://prompt/"+p+"pr-1", at, "alma://prompt/"+p+"pr-1", at)

	rec := &b32Rec{}
	norm := func(s string) string {
		return b35ISO.ReplaceAllStringFunc(s, func(ts string) string {
			if ts >= start {
				return "<NOW>"
			}
			return ts
		})
	}
	dump := func(label, q string) {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		var out []string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			parts := make([]string, len(vals))
			for i, v := range vals {
				switch x := v.(type) {
				case nil:
					parts[i] = "<nil>"
				case []byte:
					parts[i] = string(x)
				default:
					parts[i] = fmt.Sprint(x)
				}
			}
			out = append(out, strings.Join(parts, "|"))
		}
		rec.line("%s: %s", label, norm(strings.Join(out, " ; ")))
	}
	state := func(label string) {
		rec.line("== %s", label)
		dump("providers", `SELECT id, name, type, models, available_models, api_key, base_url, is_response_api, image_generation_mode, enabled, created_at, updated_at FROM providers WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("workspaces", `SELECT id, name, path, is_temporary, show_in_list, is_session, auto_worktree, created_at, updated_at FROM workspaces WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("prompt_apps", `SELECT id, name, description, icon, prompt_template, placeholders, model, tools, reasoning_effort, expects_image_result, is_incognito, enabled, shortcut, sort_order, created_at, updated_at FROM prompt_apps WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("prompts", `SELECT id, name, content, sort_order, created_at, updated_at FROM prompts WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("refs", `SELECT from_uri, to_uri, source FROM reference_links WHERE from_uri LIKE 'alma://prompt/`+p+`%' ORDER BY id`)
		dump("threads", `SELECT id, title, model, tools, prompt_app_id, workspace_id, artifact_workspace_id, is_generating, is_incognito, enable_artifacts, reasoning_effort, skill_ids, metadata, created_at, updated_at FROM chat_threads WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("messages", `SELECT id, thread_id, parent_id, slot_id, depth, parent_tool_call_id, message, timestamp, metadata, created_at, updated_at FROM chat_messages WHERE id LIKE '`+p+`%' OR thread_id LIKE '`+p+`%' ORDER BY id`)
		dump("mcp", `SELECT id, registry_id, name, description, config, enabled, status, last_error, installed_at, updated_at FROM mcp_servers WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("themes", `SELECT id, name, display_name, type, base_30, base_16, based_on, created_at, updated_at FROM custom_themes WHERE id LIKE '`+p+`%' ORDER BY id`)
		dump("settings", `SELECT key, value FROM app_settings, json_each(app_settings.settings_data) WHERE app_settings.id = 'default' AND (key LIKE 'ctB35%' OR key GLOB '[0-9]*')`)
	}
	post := func(label, body string) {
		var res *ctResp
		if body == "" {
			res = c.post("/api/data/import", nil)
		} else {
			res = c.post("/api/data/import", json.RawMessage(body))
		}
		res.Body = []byte(norm(string(res.Body)))
		rec.resp(label, res, false)
	}
	q := func(s string) string { return strings.ReplaceAll(s, "@", p) }

	// route: POST /api/data/import
	post("no body", "")
	rec.resp("no content type", c.post("/api/data/import", []byte(`{"data":{"prompts":[]}}`)), false)
	post("no data", `{}`)
	post("data 0", `{"data":0,"x":1}`)
	post("data a string", `{"data":"x"}`)
	post("data an array", `{"data":[{"providers":[]}]}`)
	state("seeded")

	all := q(`{"version":1,"data":{
	"providers":[
	  {"id":"@pv-1","name":"One","type":"anthropic","apiKey":"***REDACTED***","baseURL":"","models":[{"id":"a"},"b","a",{"id":""},{"id":3}],"enabled":false},
	  {"id":"@pv-2","name":"Two","type":"custom","apiKey":"sk","baseURL":"https://x.invalid","enabled":null},
	  {"id":"@pv-3","name":"Three","type":"openai","models":[]},
	  {"id":"@pv-old","name":"Again","type":"openai"},
	  {"id":"@pv-noname","type":"openai"}
	],
	"workspaces":[
	  {"id":"@ws-1","name":"W","path":"/ct-b35-imp/w","showInList":true,"createdAt":"2026-03-02T00:00:00.000Z"},
	  {"id":"@ws-2","name":"Hidden","path":"/ct-b35-imp/h","isTemporary":false},
	  {"id":"@ws-3","name":"Temp","path":"/ct-b35-imp/t","isTemporary":1,"showInList":true},
	  {"id":"@ws-nopath","name":"N"}
	],
	"promptApps":[
	  {"id":"@pa-1","name":"App","promptTemplate":"T {{x}}","description":"","icon":"🙂","sortOrder":4,"shortcut":"","placeholders":null,"reasoningEffort":"high","model":"p:m"},
	  {"id":"@pa-2","name":"Placeholders","promptTemplate":"T","placeholders":[{"key":"x"}],"updatedAt":"2026-03-03T00:00:00.000Z"},
	  {"id":"@pa-none","name":"No template"}
	],
	"prompts":[
	  {"id":"@pr-1","name":"ct-b35-imp-commit","content":"write it","sortOrder":-2},
	  {"id":"@pr-2","name":"ct-b35-imp-commit","content":"dup name"},
	  {"id":"@pr-3","name":"ct-b35-imp-other","content":"x","createdAt":"2026-03-04T00:00:00.000Z"}
	],
	"threads":[
	  {"id":"@t-new","title":"New","model":"p:m","promptAppId":"@pa-1","workspaceId":"@ws-1","artifactWorkspaceId":"@ws-2","enableArtifacts":1,"metadata":{"k":2,"1":"x"},"createdAt":"2026-03-05T00:00:00.000Z",
	   "messages":[
	     {"id":"@m-1","role":"user","parts":[{"type":"text","text":"hi ✓"}],"_parentId":"","_depth":0,"_metadata":[1],"createdAt":"2026-03-05T00:00:01.000Z"},
	     {"_dbId":"@m-2","id":"ui-2","role":"assistant","_parentId":"@m-1","_slotId":"s","_depth":1,"_metadata":"x","_createdAt":"2026-03-05T00:00:02.000Z","createdAt":"ignored"},
	     {"id":"@m-old","role":"user","_metadata":{"z":1}}
	   ]},
	  {"id":"@t-empty","title":"ignored","messages":[{"id":"@m-3","_metadata":null}]},
	  {"id":"@t-full","title":"ignored","messages":[{"id":"@m-4"}]},
	  {"id":"@t-bad","title":"ignored","messages":[{"id":"@m-5"}]},
	  {"id":"@t-badws","title":"FK","workspaceId":"@nope","messages":[{"id":"@m-6"}]},
	  {"id":"@t-notitle","messages":[]},
	  {"id":"@t-nomsgs","title":"No messages","metadata":"s","enableArtifacts":"","messages":"x"}
	],
	"mcpServers":[
	  {"id":"@mcp-1","name":"M","description":"d","config":{"command":"/nonexistent"},"enabled":0},
	  {"id":"@mcp-2","name":"NoConfig","enabled":false},
	  {"id":"@mcp-3","name":"Falsy","config":false,"registryId":"r","enabled":"","installedAt":"2026-03-06T00:00:00.000Z"}
	],
	"customThemes":[
	  {"id":"@th-1","name":"ct-b35-imp-mine","base30":{"a":1},"base16":{"b":2}},
	  {"id":"@th-2","name":"ct-b35-imp-mine","displayName":"D","type":"light","base30":{},"base16":{}},
	  {"id":"@th-3","name":"ct-b35-imp-other","displayName":"","type":"","basedOn":"onedark","base30":[],"base16":{}},
	  {"id":"@th-4","name":"ct-b35-imp-null","base30":{},"base16":null}
	],
	"memories":[],
	"skills":[{"id":"ignored"}],
	"settings":{"ctB35Imp":2,"917":"one","ctB35Arr":[true,null]}
	}}`)
	post("import everything", all)
	state("after the import")
	post("import it again", all)
	state("after the second import")

	// Node's catch reads the null record's id: a 500 after the first one.
	post("a null provider", q(`{"data":{"providers":[{"id":"@pv-4","name":"Four","type":"openai"},null,{"id":"@pv-5","name":"Five","type":"openai"}],"prompts":[{"id":"@pr-4","name":"ct-b35-imp-four","content":"x"}]}}`))
	// Memories are Node's (its embedding provider); the rest comes with them.
	// With no embedding model set, Node embeds with ct-b35-imp-pv-old (an
	// openai provider with a key, no baseURL): api.openai.com. Point memory
	// at a closed loopback port, so the embedding fails here as it did there.
	dead := uniq("ct-b35-embed-dead")
	c.post("/api/providers", map[string]any{
		"id": dead, "name": "CT dead embed", "type": "custom", "apiKey": "ct-key", "apiFormat": "openai-chat",
		"baseURL": ctLoopbackURL(ctClosedPort(t)) + "/v1", "enabled": true, "models": []string{"mock-dead"},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(dead)) })
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": dead + ":mock-dead"}})
	post("with memories", q(`{"data":{"prompts":[{"id":"@pr-5","name":"ct-b35-imp-five","content":"x"}],"memories":[{"id":"@mem","content":"remember"}]}}`))
	state("after the 500 and the memories")
	rec.line("lines %s", strconv.Itoa(len(rec.lines)))
	goldenCompare(t, "data-import-b35.golden.txt", rec.lines)
}
