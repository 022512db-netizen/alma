package turnrefs

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT, name TEXT, icon TEXT, remote_host_id TEXT, is_temporary INTEGER NOT NULL DEFAULT 0,
 show_in_list INTEGER NOT NULL DEFAULT 1, is_session INTEGER NOT NULL DEFAULT 0, is_worktree INTEGER NOT NULL DEFAULT 0, parent_workspace_id TEXT,
 worktree_branch TEXT, auto_worktree INTEGER NOT NULL DEFAULT 0, auto_worktree_base_branch TEXT, pr_number INTEGER, pr_url TEXT, pr_state TEXT,
 pr_base_branch TEXT, pinned_references TEXT, project_card TEXT, project_config TEXT, archived_at TEXT, additional_paths TEXT, created_at TEXT NOT NULL DEFAULT 'c', updated_at TEXT NOT NULL DEFAULT 'u');
CREATE TABLE remote_hosts (id TEXT PRIMARY KEY, name TEXT, ssh_target TEXT);
CREATE TABLE chat_threads (id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, model TEXT, tools TEXT, tools_compact_view INTEGER,
 prompt_app_id TEXT, workspace_id TEXT, artifact_workspace_id TEXT,
 is_generating INTEGER DEFAULT 0, is_favorited INTEGER DEFAULT 0, is_favorite_pinned INTEGER DEFAULT 0, favorite_pinned_order INTEGER,
 sidebar_pin_slot INTEGER, is_incognito INTEGER DEFAULT 0, enable_artifacts INTEGER DEFAULT 0, parent_thread_id TEXT,
 reasoning_effort TEXT DEFAULT 'medium', fast_mode INTEGER, skill_ids TEXT, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY NOT NULL, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT,
 depth INTEGER NOT NULL DEFAULT 0, parent_tool_call_id TEXT, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE reference_snippets (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, slot_id TEXT, message_id TEXT, text TEXT NOT NULL, text_hash TEXT NOT NULL DEFAULT 'h', title TEXT, created_at TEXT NOT NULL DEFAULT '2026-01-01T00:00:00.000Z');
`

const ts = "2026-01-01T00:00:00.000Z"

func setup(t *testing.T) *sql.DB {
	db := routetest.DB(t, schema)
	for _, q := range []string{
		`INSERT INTO remote_hosts VALUES ('h1', 'Box', 'me@box')`,
		`INSERT INTO workspaces (id, path, name, pinned_references) VALUES ('w1', '/p/alma', 'Alma', '[{"uri":"alma://snippet/s2","label":"Spec"},{"uri":"alma://thread/t1"},{"uri":"not a uri","label":"Bad"}]')`,
		`INSERT INTO workspaces (id, path, name, remote_host_id) VALUES ('w2', '/srv/x', 'X', 'h1')`,
		`INSERT INTO chat_threads (id, title, model, workspace_id, metadata, created_at, updated_at) VALUES
		 ('t1', 'Plan', 'openai:gpt', 'w1', '{"activePath":["m1","m2"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"2026-01-01T00:00:01.000Z","lastUserMessageAt":"2026-01-01T00:00:01.000Z","coverage":"active-path"}}', '` + ts + `', '` + ts + `'),
		 ('t2', 'Remote', NULL, 'w2', '{"activePath":[],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":null,"lastUserMessageAt":null,"coverage":"active-path"}}', '` + ts + `', '` + ts + `'),
		 ('t9', 'Turn', NULL, 'w1', '{"activePath":[],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":null,"lastUserMessageAt":null,"coverage":"active-path"}}', '` + ts + `', '` + ts + `')`,
		`INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, message, timestamp, created_at, updated_at) VALUES
		 ('m1', 't1', NULL, 'sl1', '{"role":"user","parts":[{"type":"text","text":" hi @[Box](alma://host/h1) there "}]}', '` + ts + `', '2026-01-01T00:00:01.000Z', '` + ts + `'),
		 ('m2', 't1', 'm1', 'sl2', '{"role":"assistant","parts":[{"type":"reasoning","text":"r"},{"type":"text","text":"first"},{"type":"text","text":"Answer line\nmore"}]}', '` + ts + `', '2026-01-01T00:00:02.000Z', '` + ts + `'),
		 ('m0', 't1', 'm1', 'sl2', '{"role":"assistant","parts":[{"type":"text","text":"old"}]}', '` + ts + `', '2026-01-01T00:00:03.000Z', '` + ts + `')`,
		`INSERT INTO reference_snippets (id, thread_id, slot_id, text, title) VALUES ('s1', 't1', 'sl2', 'Answer line', NULL), ('s2', 't1', 'sl1', 'gone text', 'Spec')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func msgs(t *testing.T, raw string) []any {
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func TestBuild(t *testing.T) {
	db := setup(t)
	ctx := context.Background()
	got, err := Build(ctx, db, "t9", msgs(t, `[
		{"role":"user","parts":[{"type":"text","text":"see @[old](alma://thread/t2)"}]},
		{"role":"assistant","parts":[{"type":"text","text":"ok"}]},
		{"role":"user","parts":[{"type":"text","text":"use @[Plan](alma://thread/t1) and @[msg](alma://message/t1/sl2), @[cut](alma://snippet/s1) @[gone](alma://snippet/nope) @[Plan](alma://thread/t1)"}]}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"<referenced_objects>",
		usageRules(),
		"\nPinned for this project (always in scope — every thread here works within these objects; they are set at the project level and CANNOT be changed or dropped from inside this conversation, even if asked):",
		"- @Spec → alma://snippet/s2 [snippet]",
		`  from "Plan" (source message has since changed)`,
		"  gone text",
		"\nReferenced in the current message:",
		"- @Plan → alma://thread/t1 [thread]",
		"  openai:gpt",
		`  2 messages (1 from the user), last active ` + ts + `. Opens with: "hi @Box there" Latest assistant reply: "Answer line more" Workspace: /p/alma (local)`,
		"  → alma thread messages t1",
		"  → alma ref resolve alma://thread/t1 --full  # full transcript",
		"- @msg → alma://thread/t1/message/sl2 [message]",
		"  title: Answer line",
		`  assistant in "Plan"`,
		"  Answer line more",
		"  → alma ref resolve alma://thread/t1/message/sl2 --full  # full text",
		"- @cut → alma://snippet/s1 [snippet]",
		"  title: Answer line",
		`  from "Plan"`,
		"  Answer line",
		"- @gone → alma://snippet/nope [snippet] (MISSING)",
		"  title: nope",
		"  This object no longer exists (deleted, renamed or moved).",
		"\nReferenced earlier in this thread (resolve if relevant):",
		"- @old → alma://thread/t2 [thread]",
		"  title: Remote",
		"</referenced_objects>",
	}, "\n")
	if got != want {
		t.Fatalf("got\n%s\n\nwant\n%s", got, want)
	}

	// The remote host's name, a pinned bad URI's header with no card.
	got, err = Build(ctx, db, "t9", msgs(t, `[{"role":"user","parts":[{"type":"text","text":"@[r](alma://thread/t2)"}]}]`))
	if err != nil || !strings.Contains(got, "0 messages (0 from the user), last active "+ts+". Workspace: /srv/x (Box)") {
		t.Fatalf("%v\n%s", err, got)
	}

	// No mentions and no pins: nothing.
	if got, err := Build(ctx, db, "t2", msgs(t, `[{"role":"user","parts":[{"type":"text","text":"hi"}]}]`)); err != nil || got != "" {
		t.Fatalf("%q %v", got, err)
	}

	// Kinds Go does not resolve, and text Node String()s, are Node's.
	for _, m := range []string{
		`[{"role":"user","parts":[{"type":"text","text":"@[B](alma://host/h1)"}]}]`,
		`[{"role":"user","parts":[{"type":"text","text":7}]}]`,
	} {
		if _, err := Build(ctx, db, "t2", msgs(t, m)); err == nil {
			t.Errorf("%s built in Go", m)
		}
	}
	// A thread whose read would migrate its active path is Node's.
	db.Exec(`UPDATE chat_threads SET metadata = '{}' WHERE id = 't2'`)
	if _, err := Build(ctx, db, "t9", msgs(t, `[{"role":"user","parts":[{"type":"text","text":"@[r](alma://thread/t2)"}]}]`)); err == nil {
		t.Error("migrating thread read in Go")
	}
}

func TestBridge(t *testing.T) {
	db := setup(t)
	s := &Service{DB: func() *sql.DB { return db }}
	post := func(body string) string {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body)))
		return w.Body.String()
	}
	if got := post(`{"threadId":"t2","messages":[{"role":"user","parts":[{"type":"text","text":"hi"}]}]}`); got != `{"result":""}` {
		t.Fatal(got)
	}
	if got := post(`{"threadId":"t9","messages":[]}`); !strings.HasPrefix(got, `{"result":"<referenced_objects>\n`) {
		t.Fatal(got)
	}
	for b, want := range map[string]string{ // G471: each names why
		`{"threadId":"t2","messages":[{"role":"user","parts":[{"type":"text","text":"\ud800"}]}]}`: "lone surrogate",
		`{"threadId":"t2"}`: "request shape",
	} {
		if got := post(b); got != `{"fallback":"turnrefs: node: `+want+`"}` {
			t.Errorf("%s: %s", b, got)
		}
	}
	s.DB = func() *sql.DB { return nil }
	if got := post(`{"threadId":"t2","messages":[]}`); got != `{"fallback":"turnrefs: node: no database"}` {
		t.Fatal(got)
	}
	t.Setenv("ALMA_NODE_TURN_REFS", "")
	if got := ChildEnv([]string{"A=1", Env + "=old"}, "u"); strings.Join(got, " ") != "A=1 "+Env+"=u" {
		t.Fatalf("%v", got)
	}
	t.Setenv("ALMA_NODE_TURN_REFS", "1")
	if got := ChildEnv([]string{Env + "=old"}, "u"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestResolve(t *testing.T) {
	db := setup(t)
	ctx := context.Background()
	for _, c := range []struct {
		uri  string
		full bool
		want string
	}{
		{"alma://thread/t1", false, `{"uri":"alma://thread/t1","kind":"thread","id":"t1","exists":true,"title":"Plan","subtitle":"openai:gpt","summary":"2 messages (1 from the user), last active ` + ts + `. Opens with: \"hi @Box there\" Latest assistant reply: \"Answer line more\" Workspace: /p/alma (local)","payload":{"title":"Plan","model":"openai:gpt","messageCount":2,"workspaceId":"w1","workspacePath":"/p/alma","updatedAt":"` + ts + `","opening":"hi @Box there","latest":"Answer line more"},"actions":["alma thread messages t1","alma ref resolve alma://thread/t1 --full  # full transcript"],"nav":{"route":"/chat/t1","threadId":"t1"},"surfaceActions":[{"labelKey":"goToThread","surface":"route","params":{"route":"/chat/t1"}}],"updatedAt":1767225600000}`},
		{"alma://thread/t2", false, `{"uri":"alma://thread/t2","kind":"thread","id":"t2","exists":true,"title":"Remote","summary":"0 messages (0 from the user), last active ` + ts + `. Workspace: /srv/x (Box)","payload":{"title":"Remote","model":null,"messageCount":0,"workspaceId":"w2","workspacePath":"/srv/x","updatedAt":"` + ts + `","opening":null,"latest":null},"actions":["alma thread messages t2","alma ref resolve alma://thread/t2 --full  # full transcript"],"nav":{"route":"/chat/t2","threadId":"t2"},"surfaceActions":[{"labelKey":"goToThread","surface":"route","params":{"route":"/chat/t2"}}],"updatedAt":1767225600000}`},
		{"alma://thread/t1/message/sl2", false, `{"uri":"alma://thread/t1/message/sl2","kind":"message","id":"t1/sl2","exists":true,"title":"Answer line","subtitle":"assistant in \"Plan\"","summary":"Answer line more","payload":{"threadId":"t1","slotId":"sl2","messageId":"m2","role":"assistant","createdAt":"2026-01-01T00:00:02.000Z","isLatestVersion":true},"actions":["alma ref resolve alma://thread/t1/message/sl2 --full  # full text"],"nav":{"route":"/chat/t1#msg-m2","threadId":"t1","messageId":"m2"},"surfaceActions":[{"labelKey":"goToMessage","surface":"route","params":{"route":"/chat/t1#msg-m2"}}],"updatedAt":1767225600000}`},
		{"alma://snippet/s1", false, `{"uri":"alma://snippet/s1","kind":"snippet","id":"s1","exists":true,"title":"Answer line","subtitle":"from \"Plan\"","summary":"Answer line","body":"Answer line","payload":{"threadId":"t1","messageId":null,"slotId":"sl2","textHash":"h","sourceDrift":false,"createdAt":"` + ts + `"},"nav":{"route":"/chat/t1","threadId":"t1"},"updatedAt":1767225600000}`},
		{"alma://snippet/nope", true, `{"uri":"alma://snippet/nope","kind":"snippet","id":"nope","exists":false,"title":"nope","summary":"This object no longer exists (deleted, renamed or moved)."}`},
	} {
		got, found, err := Resolve(ctx, db, c.uri, c.full)
		if err != nil || !found || string(jsonx.Marshal(got)) != c.want {
			t.Errorf("%s: %v %v\n got %s\nwant %s", c.uri, found, err, jsonx.Marshal(got), c.want)
		}
	}
	if _, found, err := Resolve(ctx, db, "nope", false); found || err != nil {
		t.Errorf("non-URI: %v %v", found, err)
	}
	for _, c := range []struct {
		uri  string
		full bool
	}{{"alma://thread/t1", true}, {"alma://thread/t1/message/sl2", true}, {"alma://host/h1", false}} {
		if _, _, err := Resolve(ctx, db, c.uri, c.full); err == nil {
			t.Errorf("%s full=%v resolved in Go", c.uri, c.full)
		}
	}
}
