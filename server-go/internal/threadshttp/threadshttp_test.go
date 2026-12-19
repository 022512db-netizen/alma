package threadshttp

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, path TEXT, is_temporary INTEGER NOT NULL DEFAULT 0, project_config TEXT);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
 prompt_app_id TEXT, workspace_id TEXT REFERENCES workspaces(id), artifact_workspace_id TEXT REFERENCES workspaces(id),
 is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER,
 sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0, enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT,
 reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
CREATE TABLE channel_mappings (id TEXT PRIMARY KEY, thread_id TEXT, attached INTEGER NOT NULL DEFAULT 0);
CREATE TABLE gallery_images (id TEXT PRIMARY KEY, message_id TEXT);
CREATE TABLE reference_links (id TEXT PRIMARY KEY, message_id TEXT);
CREATE TABLE thread_trash (thread_id TEXT PRIMARY KEY, title TEXT NOT NULL, workspace_id TEXT, artifact_workspace_id TEXT,
 message_count INTEGER NOT NULL DEFAULT 0, deleted_at TEXT NOT NULL, payload TEXT NOT NULL);
`

type sent struct {
	typ  string
	data string
}

func setup(t *testing.T) (*sql.DB, *router.Registry, *[]sent) {
	t.Helper()
	db := routetest.DB(t, schema)
	var log []sent
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }, ThreadSync: func(_ context.Context, typ string, data any) error {
		log = append(log, sent{typ, string(jsonx.Marshal(data))})
		return nil
	}})
	return db, reg, &log
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

const ts = "2026-01-01T00:00:00.000Z"

func thread(t *testing.T, db *sql.DB, id, title, meta string) {
	t.Helper()
	exec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, id, title, meta, ts, ts)
}

func message(t *testing.T, db *sql.DB, id, threadID, slot, created, stamp string) {
	t.Helper()
	var s any
	if slot != "" {
		s = slot
	}
	exec(t, db, `INSERT INTO chat_messages (id, thread_id, slot_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, '{"role":"user"}', ?, ?, ?)`,
		id, threadID, s, stamp, created, created)
}

func isDefer(t *testing.T, reg *router.Registry, method, target, body string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, method, target, body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s %s %s: err = %v, want defer", method, target, body, err)
	}
}

const threadKeys = "id,title,model,tools,toolsCompactView,promptAppId,workspaceId,artifactWorkspaceId,isGenerating,isFavorited,isFavoritePinned,favoritePinnedOrder,sidebarPinSlot,isIncognito,enableArtifacts,parentThreadId,reasoningEffort,fastMode,skillIds,metadata,createdAt,updatedAt"

func TestListFilters(t *testing.T) {
	db, reg, _ := setup(t)
	thread(t, db, "a", "plain", `{"activePath":["m1"],"savedTails":{},"x":1}`)
	thread(t, db, "b", "⏰ Cron: daily", `{}`)
	thread(t, db, "c", "c", `{"isCron":true}`)
	thread(t, db, "d", "team", `{"teamChannel":"x"}`)
	thread(t, db, "e", "mapped", `{}`)
	exec(t, db, `INSERT INTO channel_mappings (id, thread_id) VALUES ('cm', 'e')`)
	ids := func(v any) string {
		var out []string
		for _, x := range v.([]any) {
			out = append(out, x.(*jsonx.Object).Val("id").(string))
		}
		return strings.Join(out, ",")
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/threads", "", 200)); got != "a" {
		t.Fatalf("list = %s", got)
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/threads?showExternal=true", "", 200)); got != "a,e" && got != "e,a" {
		t.Fatalf("showExternal = %s", got)
	}
	if got := ids(routetest.Want(t, reg, "GET", "/api/threads?includeCron=true", "", 200)); got != "a,b,c" && got != "c,b,a" {
		t.Fatalf("includeCron = %s", got)
	}
	full := routetest.Want(t, reg, "GET", "/api/threads", "", 200).([]any)[0].(*jsonx.Object)
	if strings.Join(full.Keys(), ",") != threadKeys {
		t.Fatalf("keys = %v", full.Keys())
	}
	if string(jsonx.Marshal(full.Val("metadata"))) != `{"activePath":["m1"],"savedTails":{},"x":1}` {
		t.Fatalf("full metadata = %s", jsonx.Marshal(full.Val("metadata")))
	}
	item := routetest.Want(t, reg, "GET", "/api/threads?fields=list", "", 200).([]any)[0].(*jsonx.Object)
	if string(jsonx.Marshal(item.Val("metadata"))) != `{"x":1}` || strings.Join(item.Keys(), ",") != threadKeys {
		t.Fatalf("list item = %s", jsonx.Marshal(item))
	}
	// ids: no filters at all.
	if got := ids(routetest.Want(t, reg, "GET", "/api/threads?ids=b,,d,zz", "", 200)); got != "b,d" && got != "d,b" {
		t.Fatalf("ids = %s", got)
	}
	if v := routetest.Want(t, reg, "GET", "/api/threads?ids=,", "", 200).([]any); len(v) != 0 {
		t.Fatalf("ids=, = %v", v)
	}
	isDefer(t, reg, "GET", "/api/threads?ids=a&ids=b", "")
}

func TestCreate(t *testing.T) {
	db, reg, log := setup(t)
	if e := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":""}`, 400); e.Val("error") != "Title is required" {
		t.Fatal(e.Val("error"))
	}
	row := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Hi","workspaceId":"gone","reasoningEffort":"high"}`, 201)
	if strings.Join(row.Keys(), ",") != threadKeys || row.Val("workspaceId") != nil || row.Val("reasoningEffort") != "high" ||
		row.Val("isGenerating") != false || string(jsonx.Marshal(row.Val("metadata"))) != "{}" || row.Val("model") != nil {
		t.Fatalf("row = %s", jsonx.Marshal(row))
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_created" || (*log)[0].data != string(jsonx.Marshal(row)) {
		t.Fatalf("log = %v", *log)
	}

	// Default workspace from settings, project defaults from its config.
	exec(t, db, `INSERT INTO workspaces (id, name, project_config) VALUES ('w', 'W', '{"defaultModel":" p:m ","defaultReasoningEffort":"low"}')`)
	exec(t, db, `INSERT INTO app_settings VALUES ('default', '{"general":{"defaultWorkspaceId":"w"}}')`)
	// Explicit request reasoningEffort wins over project defaultReasoningEffort (Discord: youngw).
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"P","reasoningEffort":"high"}`, 201)
	if row.Val("workspaceId") != "w" || row.Val("model") != "p:m" || row.Val("reasoningEffort") != "high" {
		t.Fatalf("project explicit effort row = %s", jsonx.Marshal(row))
	}
	// Omitted reasoningEffort inherits project defaultReasoningEffort.
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"P2"}`, 201)
	if row.Val("workspaceId") != "w" || row.Val("model") != "p:m" || row.Val("reasoningEffort") != "low" {
		t.Fatalf("project default effort row = %s", jsonx.Marshal(row))
	}
	if row.Val("fastMode") != nil {
		t.Fatalf("fastMode without a project default = %v", row.Val("fastMode"))
	}
	// A project whose chats start in Fast mode (Discord: Lifesign).
	exec(t, db, `UPDATE workspaces SET project_config = '{"defaultFastMode":true}' WHERE id = 'w'`)
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"F"}`, 201)
	if row.Val("fastMode") != true || row.Val("reasoningEffort") != "medium" {
		t.Fatalf("fast project row = %s", jsonx.Marshal(row))
	}
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"N","noProject":true,"model":"x:y","reasoningEffort":"bogus"}`, 201)
	if row.Val("workspaceId") != nil || row.Val("model") != "x:y" || row.Val("reasoningEffort") != "medium" {
		t.Fatalf("noProject row = %s", jsonx.Marshal(row))
	}
	isDefer(t, reg, "POST", "/api/threads", `{"title":"A","enableArtifacts":true}`)
	isDefer(t, reg, "POST", "/api/threads", `{"title":5}`)
	isDefer(t, reg, "POST", "/api/threads", `{"title":"\ud800"}`)
}

func TestCreateNewChatReasoningEffort(t *testing.T) {
	db, reg, _ := setup(t)
	exec(t, db, `INSERT INTO app_settings VALUES ('default', '{"chat":{"newChatReasoningEffort":"low"}}')`)

	// Omitted reasoningEffort (e.g. `alma thread create test`) inherits chat.newChatReasoningEffort.
	row := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"CLI default"}`, 201)
	if row.Val("reasoningEffort") != "low" {
		t.Fatalf("omitted effort = %v, want low", row.Val("reasoningEffort"))
	}

	// Explicit request reasoningEffort overrides chat.newChatReasoningEffort when project has no default.
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Explicit","reasoningEffort":"high"}`, 201)
	if row.Val("reasoningEffort") != "high" {
		t.Fatalf("explicit effort = %v, want high", row.Val("reasoningEffort"))
	}

	// Project defaultReasoningEffort wins over chat.newChatReasoningEffort.
	exec(t, db, `INSERT INTO workspaces (id, name, project_config) VALUES ('wp', 'WP', '{"defaultReasoningEffort":"xhigh"}')`)
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Project","workspaceId":"wp"}`, 201)
	if row.Val("reasoningEffort") != "xhigh" {
		t.Fatalf("project effort = %v, want xhigh", row.Val("reasoningEffort"))
	}

	// Invalid chat.newChatReasoningEffort falls back to column default 'medium'.
	exec(t, db, `UPDATE app_settings SET settings_data = '{"chat":{"newChatReasoningEffort":"invalid"}}' WHERE id = 'default'`)
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Invalid global"}`, 201)
	if row.Val("reasoningEffort") != "medium" {
		t.Fatalf("invalid global effort = %v, want medium", row.Val("reasoningEffort"))
	}
}

func TestUpdate(t *testing.T) {
	db, reg, log := setup(t)
	thread(t, db, "t", "T", `{"keep":1,"activePath":["m1"]}`)
	message(t, db, "m1", "t", "", ts, ts)
	message(t, db, "m2", "t", "", ts, ts)
	if e := routetest.Obj(t, reg, "PUT", "/api/threads/nope", `{"title":"x"}`, 404); e.Val("error") != "Thread not found" {
		t.Fatal(e.Val("error"))
	}
	row := routetest.Obj(t, reg, "PUT", "/api/threads/t", `{"title":"New","sidebarPinSlot":2,"isFavorited":1,"metadata":{"activePath":["m1","ghost","m2"],"z":true}}`, 200)
	if row.Val("title") != "New" || row.Val("sidebarPinSlot") != nil || row.Val("isFavorited") != true || row.Val("updatedAt") == ts {
		t.Fatalf("row = %s", jsonx.Marshal(row))
	}
	if m := string(jsonx.Marshal(row.Val("metadata"))); m != `{"keep":1,"activePath":["m1","m2"],"z":true,"titleByUser":true}` {
		t.Fatalf("metadata = %s", m)
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_updated" || (*log)[0].data != string(jsonx.Marshal(row)) {
		t.Fatalf("log = %v", *log)
	}
	exec(t, db, `UPDATE chat_threads SET updated_at = ? WHERE id = 't'`, ts)
	row = routetest.Obj(t, reg, "PUT", "/api/threads/t", `{"skipUpdatedAt":true,"tools":["a"],"metadata":null}`, 200)
	if row.Val("updatedAt") != ts || string(jsonx.Marshal(row.Val("tools"))) != `["a"]` {
		t.Fatalf("skip row = %s", jsonx.Marshal(row))
	}
	// A rename marks the title as the person's; the same title or no title does not.
	thread(t, db, "r", "Auto", `{"a":1}`)
	if m := string(jsonx.Marshal(routetest.Obj(t, reg, "PUT", "/api/threads/r", `{"title":"Auto"}`, 200).Val("metadata"))); m != `{"a":1}` {
		t.Fatalf("same title metadata = %s", m)
	}
	if m := string(jsonx.Marshal(routetest.Obj(t, reg, "PUT", "/api/threads/r", `{"title":"Mine","skipUpdatedAt":true}`, 200).Val("metadata"))); m != `{"a":1,"titleByUser":true}` {
		t.Fatalf("renamed metadata = %s", m)
	}
	isDefer(t, reg, "PUT", "/api/threads/t", `{"enableArtifacts":true}`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"id":"other"}`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"metadata":[1]}`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"skipUpdatedAt":true}`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"title":7}`)
}

func TestSidebarPin(t *testing.T) {
	db, reg, log := setup(t)
	thread(t, db, "a", "A", `{}`)
	thread(t, db, "b", "B", `{}`)
	for _, body := range []string{`{}`, `{"slot":4}`, `{"slot":1.5}`, `{"slot":"1"}`} {
		if e := routetest.Obj(t, reg, "PUT", "/api/threads/a/sidebar-pin", body, 400); e.Val("error") != "slot must be null or an integer from 1 to 3" {
			t.Fatal(e.Val("error"))
		}
	}
	routetest.Obj(t, reg, "PUT", "/api/threads/zz/sidebar-pin", `{"slot":1}`, 404)
	r := routetest.Obj(t, reg, "PUT", "/api/threads/a/sidebar-pin", `{"slot":1}`, 200)
	if r.Val("replacedThreadId") != nil || r.Val("thread").(*jsonx.Object).Val("sidebarPinSlot") != 1.0 || strings.Join(r.Keys(), ",") != "thread,replacedThreadId" {
		t.Fatalf("pin = %s", jsonx.Marshal(r))
	}
	*log = nil
	r = routetest.Obj(t, reg, "PUT", "/api/threads/b/sidebar-pin", `{"slot":1}`, 200)
	if r.Val("replacedThreadId") != "a" || len(*log) != 2 || !strings.Contains((*log)[0].data, `"id":"a"`) || !strings.Contains((*log)[1].data, `"id":"b"`) {
		t.Fatalf("replace = %s log = %v", jsonx.Marshal(r), *log)
	}
	if !strings.Contains((*log)[0].data, `"sidebarPinSlot":null`) {
		t.Fatalf("evicted = %s", (*log)[0].data)
	}
	r = routetest.Obj(t, reg, "PUT", "/api/threads/b/sidebar-pin", `{"slot":null}`, 200)
	if r.Val("thread").(*jsonx.Object).Val("sidebarPinSlot") != nil {
		t.Fatalf("unpin = %s", jsonx.Marshal(r))
	}
}

func TestMessages(t *testing.T) {
	db, reg, _ := setup(t)
	thread(t, db, "t", "T", `{}`)
	message(t, db, "m2", "t", "", ts, "2026-01-01T00:00:02.000Z")
	message(t, db, "m1", "t", "", ts, "2026-01-01T00:00:01.000Z")
	message(t, db, "m3", "t", "", ts, "2026-01-01T00:00:03.000Z")
	exec(t, db, `UPDATE chat_messages SET parent_tool_call_id = 'tc' WHERE id = 'm3'`)
	all := routetest.Want(t, reg, "GET", "/api/threads/t/messages", "", 200).([]any)
	if len(all) != 3 || all[0].(*jsonx.Object).Val("id") != "m1" {
		t.Fatalf("all = %s", jsonx.Marshal(all))
	}
	if k := strings.Join(all[0].(*jsonx.Object).Keys(), ","); k != "id,threadId,parentId,slotId,depth,parentToolCallId,message,timestamp,metadata,createdAt,updatedAt" {
		t.Fatal(k)
	}
	if v := routetest.Want(t, reg, "GET", "/api/threads/none/messages", "", 200).([]any); len(v) != 0 {
		t.Fatal(v)
	}
	p := routetest.Obj(t, reg, "GET", "/api/threads/t/messages?page=1&limit=1", "", 200)
	if strings.Join(p.Keys(), ",") != "messages,total,scope,missingMessageIds,offset,limit,hasMore,nextOffset" ||
		p.Val("total") != 2.0 || p.Val("scope") != "stored-versions" || p.Val("hasMore") != true || p.Val("nextOffset") != 1.0 {
		t.Fatalf("page = %s", jsonx.Marshal(p))
	}
	exec(t, db, `UPDATE chat_threads SET metadata = '{"activePath":["m1","gone","m2",4]}' WHERE id = 't'`)
	p = routetest.Obj(t, reg, "GET", "/api/threads/t/messages?page=1&offset=1&limit=5", "", 200)
	if string(jsonx.Marshal(p.Val("missingMessageIds"))) != `["gone"]` || p.Val("total") != 3.0 || p.Val("scope") != "active-path" ||
		p.Val("hasMore") != false || p.Val("nextOffset") != nil || len(p.Val("messages").([]any)) != 1 {
		t.Fatalf("path page = %s", jsonx.Marshal(p))
	}
	for _, q := range []string{"limit=0", "limit=101", "offset=-1", "limit=1.5", "limit=x"} {
		if e := routetest.Obj(t, reg, "GET", "/api/threads/t/messages?page=1&"+q, "", 400); e.Val("error") != "limit must be 1–100 and offset a nonnegative integer" {
			t.Fatal(q, e.Val("error"))
		}
	}
	routetest.Obj(t, reg, "GET", "/api/threads/none/messages?page=1", "", 404)
	sub := routetest.Want(t, reg, "GET", "/api/threads/t/subagent-messages", "", 200).([]any)
	if len(sub) != 1 || sub[0].(*jsonx.Object).Val("id") != "m3" {
		t.Fatalf("sub = %s", jsonx.Marshal(sub))
	}
}

func TestDeleteMessage(t *testing.T) {
	db, reg, log := setup(t)
	thread(t, db, "t", "T", `{}`)
	message(t, db, "m1", "t", "", ts, ts)
	exec(t, db, `INSERT INTO gallery_images VALUES ('g', 'm1')`)
	exec(t, db, `INSERT INTO reference_links VALUES ('r', 'm1')`)
	if e := routetest.Obj(t, reg, "DELETE", "/api/messages/none", "", 404); e.Val("error") != "Message not found" {
		t.Fatal(e.Val("error"))
	}
	w, err := routetest.Do(t, reg, "DELETE", "/api/messages/m1", "")
	if err != nil || w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("delete = %d %s %v", w.Code, w.Body, err)
	}
	if len(*log) != 1 || (*log)[0].typ != "message_deleted" || (*log)[0].data != `{"id":"m1","threadId":"t"}` {
		t.Fatalf("log = %v", *log)
	}
	var n int
	db.QueryRow(`SELECT (SELECT count(*) FROM chat_messages) + (SELECT count(*) FROM gallery_images) + (SELECT count(*) FROM reference_links)`).Scan(&n)
	var up string
	db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id = 't'`).Scan(&up)
	if n != 0 || up == ts {
		t.Fatalf("left %d rows, updated_at %s", n, up)
	}
}

func TestSwitchVersion(t *testing.T) {
	db, reg, log := setup(t)
	thread(t, db, "t", "T", `{"x":1,"activePath":["u","a1","f1"],"savedTails":{"a2":["f2"]}}`)
	message(t, db, "u", "t", "", "2026-01-01T00:00:00.000Z", "2026-01-01T00:00:00.000Z")
	message(t, db, "a1", "t", "", "2026-01-01T00:00:01.000Z", "2026-01-01T00:00:01.000Z")
	message(t, db, "f1", "t", "", "2026-01-01T00:00:02.000Z", "2026-01-01T00:00:02.000Z")
	message(t, db, "a2", "t", "a1", "2026-01-01T00:00:03.000Z", "2026-01-01T00:00:03.000Z")
	message(t, db, "f2", "t", "", "2026-01-01T00:00:04.000Z", "2026-01-01T00:00:04.000Z")

	r := routetest.Obj(t, reg, "POST", "/api/messages/a1/switch-version", `{"direction":"next"}`, 200)
	if string(jsonx.Marshal(r)) != `{"activePath":["u","a2","f2"]}` {
		t.Fatalf("next = %s", jsonx.Marshal(r))
	}
	var meta string
	db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = 't'`).Scan(&meta)
	if meta != `{"x":1,"activePath":["u","a2","f2"],"savedTails":{"a2":["f2"],"a1":["f1"]}}` {
		t.Fatalf("metadata = %s", meta)
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_updated" || !strings.Contains((*log)[0].data, `"id":"t"`) {
		t.Fatalf("log = %v", *log)
	}
	r = routetest.Obj(t, reg, "POST", "/api/messages/a2/switch-version", `{"toMessageId":"a1"}`, 200)
	if string(jsonx.Marshal(r)) != `{"activePath":["u","a1","f1"]}` {
		t.Fatalf("to = %s", jsonx.Marshal(r))
	}
	// Not on the path: no write, still a broadcast.
	r = routetest.Obj(t, reg, "POST", "/api/messages/a2/switch-version", `{"direction":"prev"}`, 200)
	if string(jsonx.Marshal(r)) != `{"activePath":["u","a1","f1"]}` || len(*log) != 3 {
		t.Fatalf("off path = %s, %d broadcasts", jsonx.Marshal(r), len(*log))
	}
	routetest.Obj(t, reg, "POST", "/api/messages/none/switch-version", `{}`, 404)
	isDefer(t, reg, "POST", "/api/messages/a1/switch-version", `{"toMessageId":5}`)
	exec(t, db, `UPDATE chat_messages SET created_at = 'yesterday' WHERE id = 'a2'`)
	isDefer(t, reg, "POST", "/api/messages/a1/switch-version", `{}`)
}

func TestWritesDeferWithoutBroadcast(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, &Service{DB: func() *sql.DB { return db }})
	thread(t, db, "t", "T", `{}`)
	isDefer(t, reg, "PUT", "/api/threads/t", `{"title":"x"}`)
	isDefer(t, reg, "POST", "/api/threads", `{"title":"x"}`)
	isDefer(t, reg, "DELETE", "/api/messages/x", "")
	routetest.Want(t, reg, "GET", "/api/threads", "", 200)
}
