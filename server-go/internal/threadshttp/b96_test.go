package threadshttp

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const b96Schema = schema + `
CREATE TABLE prompt_apps (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT, icon TEXT, prompt_template TEXT NOT NULL,
 placeholders TEXT NOT NULL, model TEXT, tools TEXT, reasoning_effort TEXT, expects_image_result INTEGER NOT NULL DEFAULT 0,
 is_incognito INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1, shortcut TEXT, window_width INTEGER, window_height INTEGER,
 font_size INTEGER, sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE prompt_app_executions (id TEXT PRIMARY KEY, prompt_app_id TEXT NOT NULL REFERENCES prompt_apps(id) ON DELETE CASCADE,
 thread_id TEXT REFERENCES chat_threads(id) ON DELETE SET NULL, input_values TEXT NOT NULL, generated_prompt TEXT NOT NULL,
 attachment_count INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL);
`

func setupB96(t *testing.T, withDefault bool) (*sql.DB, *router.Registry, *[]sent) {
	t.Helper()
	db := routetest.DB(t, b96Schema)
	dir := t.TempDir()
	if withDefault {
		exec(t, db, `INSERT INTO workspaces (id, name, path) VALUES ('other', 'x', '/elsewhere'), ('def', 'Default', ?)`, filepath.Join(dir, "workspaces", "default"))
	}
	var log []sent
	reg := router.New("")
	RegisterPromptAppExecute(reg, &Service{DB: func() *sql.DB { return db }, DataDir: dir, ThreadSync: func(_ context.Context, typ string, data any) error {
		log = append(log, sent{typ, string(jsonx.Marshal(data))})
		return nil
	}})
	return db, reg, &log
}

func promptApp(t *testing.T, db *sql.DB, id, template, model, tools, effort string, incognito int) {
	t.Helper()
	var m, tl, e any
	if model != "-" {
		m = model
	}
	if tools != "" {
		tl = tools
	}
	if effort != "" {
		e = effort
	}
	exec(t, db, `INSERT INTO prompt_apps (id, name, prompt_template, placeholders, model, tools, reasoning_effort, is_incognito, created_at, updated_at)
		VALUES (?, ?, ?, '[]', ?, ?, ?, ?, ?, ?)`, id, "App "+id, template, m, tl, e, incognito, ts, ts)
}

func TestFillPromptTemplate(t *testing.T) {
	for _, c := range []struct{ tmpl, inputs, want string }{
		// JS key order: integer-like keys first, ascending.
		{"{{1}} {{2}} {{a}} {{b}}", `{"b":"B","2":"two","a":"{{b}}","1":"one"}`, "one two {{b}} B"},
		{"{{x}}", `{"x":"{{y}}","y":"Y"}`, "Y"},
		{"[{{\tk\u00a0}}] [{{\u2028k\ufeff}}] [｛｛k}}] [{{k｝｝] [{{ k }] [{{\u200bk}}]", `{"k":"v"}`, "[v] [v] [v] [v] [{{ k }] [{{\u200bk}}]"},
		{"{{n}} {{f}} {{e}} {{z}} {{a}} {{o}} {{t}} {{F}} {{s}}", `{"n":null,"f":1.5,"e":1e21,"z":-0,"a":[1,[2,3],null],"o":{"x":1},"t":true,"F":false,"s":""}`,
			"null 1.5 1e+21 0 1,2,3, [object Object] Yes No "},
		{"{{a+b(c)}} {{[x]}} {{\\d}} {{}} {{ }} {{.}} {{a}}", `{"a+b(c)":"1","[x]":"2","\\d":"3","":"E",".":"dot","a":"A"}`, "1 2 3 E E dot A"},
		{"{{名前}} {{😀}} ｛｛名前｝｝", `{"名前":"太郎","😀":"smile"}`, "太郎 smile 太郎"},
	} {
		v, err := jsonx.Parse([]byte(c.inputs))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		got, ok := fillPromptTemplate(c.tmpl, o)
		if !ok || got != c.want {
			t.Errorf("fill(%q, %s) = %q %v, want %q", c.tmpl, c.inputs, got, ok, c.want)
		}
	}
	o := jsonx.NewObject()
	o.Set("k", "$&")
	if _, ok := fillPromptTemplate("{{k}}", o); ok {
		t.Fatal("a $ in a value is Node's")
	}
	if got, ok := fillPromptTemplate("{{k}}", nil); !ok || got != "{{k}}" {
		t.Fatalf("nil inputs = %q", got)
	}
}

func TestAttachmentCountArg(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int64
		ok   bool
	}{{nil, 0, true}, {false, 0, true}, {0.0, 0, true}, {"", 0, true}, {7.0, 7, true}, {1.5, 0, false}, {"3", 0, false}, {true, 0, false}} {
		got, ok := attachmentCountArg(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("attachmentCountArg(%v) = %d %v, want %d %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPromptAppExecute(t *testing.T) {
	db, reg, log := setupB96(t, true)
	promptApp(t, db, "p1", "Do {{task}} ok={{ok}}", "prov:m", `["bash"]`, "low", 1)
	promptApp(t, db, "p2", "plain {{x}}", "", `[]`, "", 0)

	res := routetest.Want(t, reg, "POST", "/api/prompt-apps/p1/execute", `{"inputValues":{"task":"X","ok":true},"attachmentCount":2}`, 201).(*jsonx.Object)
	if strings.Join(res.Keys(), ",") != "execution,thread,generatedPrompt" || res.Val("generatedPrompt") != "Do X ok=Yes" {
		t.Fatalf("res = %s", jsonx.Marshal(res))
	}
	th := res.Val("thread").(*jsonx.Object)
	if strings.Join(th.Keys(), ",") != threadKeys {
		t.Fatalf("thread keys = %v", th.Keys())
	}
	for k, want := range map[string]string{
		"title": `"App p1"`, "model": `"prov:m"`, "tools": `["bash"]`, "promptAppId": `"p1"`, "workspaceId": `"def"`,
		"reasoningEffort": `"low"`, "isIncognito": "true", "isGenerating": "false", "metadata": "{}", "parentThreadId": "null",
	} {
		if got := string(jsonx.Marshal(th.Val(k))); got != want {
			t.Errorf("thread.%s = %s, want %s", k, got, want)
		}
	}
	ex := res.Val("execution").(*jsonx.Object)
	if strings.Join(ex.Keys(), ",") != "id,promptAppId,threadId,inputValues,generatedPrompt,attachmentCount,createdAt" ||
		ex.Val("threadId") != th.Val("id") || jsonx.MarshalString(ex.Val("inputValues")) != `{"task":"X","ok":true}` || ex.Val("attachmentCount") != 2.0 {
		t.Fatalf("execution = %s", jsonx.Marshal(ex))
	}
	if len(*log) != 1 || (*log)[0].typ != "thread_created" || (*log)[0].data != jsonx.MarshalString(th) {
		t.Fatalf("broadcasts = %v", *log)
	}

	// Defaults: an empty model is NULL, an empty tools array is kept (truthy),
	// no effort is medium; falsy inputValues are stored as {}.
	res = routetest.Want(t, reg, "POST", "/api/prompt-apps/p2/execute", `{"inputValues":0}`, 201).(*jsonx.Object)
	th = res.Val("thread").(*jsonx.Object)
	if th.Val("model") != nil || jsonx.MarshalString(th.Val("tools")) != "[]" || th.Val("reasoningEffort") != "medium" || th.Val("isIncognito") != false {
		t.Fatalf("defaults = %s", jsonx.Marshal(th))
	}
	if ex := res.Val("execution").(*jsonx.Object); jsonx.MarshalString(ex.Val("inputValues")) != "{}" || ex.Val("attachmentCount") != 0.0 {
		t.Fatalf("defaults execution = %s", jsonx.Marshal(ex))
	}

	if e := routetest.Want(t, reg, "POST", "/api/prompt-apps/nope/execute", `{}`, 404).(*jsonx.Object); e.Val("error") != "Prompt app not found" {
		t.Fatalf("missing = %v", jsonx.Marshal(e))
	}

	for _, body := range []string{
		``, `[]`, `{"inputValues":["a"]}`, `{"inputValues":"abc"}`, `{"inputValues":{"k":"$1"}}`,
		`{"attachmentCount":"3"}`, `{"attachmentCount":1.5}`, `{"inputValues":{"k":"\ud800"}}`,
	} {
		isDefer(t, reg, "POST", "/api/prompt-apps/p1/execute", body)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_threads`).Scan(&n)
	if n != 2 {
		t.Fatalf("threads = %d, want 2 (a deferred request writes nothing)", n)
	}
}

func TestPromptAppExecuteNoDefaultWorkspace(t *testing.T) {
	db, reg, log := setupB96(t, false)
	promptApp(t, db, "p1", "x", "-", "", "", 0)
	isDefer(t, reg, "POST", "/api/prompt-apps/p1/execute", `{}`)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_threads`).Scan(&n)
	if n != 0 || len(*log) != 0 {
		t.Fatalf("threads = %d, broadcasts = %v", n, *log)
	}
}
