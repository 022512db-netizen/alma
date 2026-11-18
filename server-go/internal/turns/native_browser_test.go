package turns

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fakeIAB struct {
	connected bool
	targets   []any
	reply     func(op string, body *jsonx.Object) (int, any)
	got       []string
}

func (f *fakeIAB) Connected() bool { return f.connected }
func (f *fakeIAB) Targets() []any  { return f.targets }
func (f *fakeIAB) Request(_ context.Context, op string, body any) (int, any) {
	o := body.(*jsonx.Object)
	f.got = append(f.got, op+" "+jsonx.MarshalString(o))
	return f.reply(op, o)
}

func iabObj(s string) any {
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

func browserTestDB(t *testing.T) func() *sql.DB {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, enable_artifacts INTEGER, artifact_workspace_id TEXT, workspace_id TEXT);
INSERT INTO chat_threads VALUES ('th1', 0, 'art1', 'ws1'), ('th2', 1, 'art2', 'ws2'), ('th3', 1, '', 'ws3'), ('th4', NULL, NULL, NULL);`)
	return func() *sql.DB { return db }
}

func TestNativeBrowser(t *testing.T) {
	db := browserTestDB(t)
	run := func(h *fakeIAB, thread, kind, input string) string {
		t.Helper()
		in, err := jsjson.Decode([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		b := &nativeBrowser{host: h, thread: thread, db: db}
		v, err := browserRun(context.Background(), b, kind, in.(*jsjson.Object))
		if err != nil {
			return "throw: " + err.Error()
		}
		return jsjson.MarshalString(v)
	}
	ok := func(body string) func(string, *jsonx.Object) (int, any) {
		return func(string, *jsonx.Object) (int, any) { return 200, iabObj(body) }
	}
	hint := " " + nativeBrowserHint

	cases := []struct {
		name, thread, kind, input string
		host                      *fakeIAB
		want                      string
		req                       string // the request the host got ("" none)
	}{
		{"open: url and title from the host", "th1", "BrowserOpen", `{"url":"https://a.test/"}`,
			&fakeIAB{connected: true, reply: ok(`{"url":"https://a.test/x","title":"A"}`)},
			`{"url":"https://a.test/x","title":"A"}`, `navigate {"url":"https://a.test/","workspace":"ws1","thread":"th1"}`},
		{"open: empty url keeps the input's, a non-string title is empty", "th2", "BrowserOpen", `{"url":"https://b.test/"}`,
			&fakeIAB{connected: true, reply: ok(`{"url":"","title":5}`)},
			`{"url":"https://b.test/","title":""}`, `navigate {"url":"https://b.test/","workspace":"art2","thread":"th2"}`},
		{"open: an array body is {}", "th3", "BrowserOpen", `{"url":"https://c.test/"}`,
			&fakeIAB{connected: true, reply: ok(`[1]`)},
			`{"url":"https://c.test/","title":""}`, `navigate {"url":"https://c.test/","workspace":"ws3","thread":"th3"}`},
		{"open: no workspace, no thread", "", "BrowserOpen", `{"url":"https://d.test/"}`,
			&fakeIAB{connected: true, reply: ok(`{}`)},
			`{"url":"https://d.test/","title":""}`, `navigate {"url":"https://d.test/"}`},
		{"open: unknown thread", "th9", "BrowserOpen", `{"url":"https://d.test/"}`,
			&fakeIAB{connected: true, reply: ok(`{}`)},
			`{"url":"https://d.test/","title":""}`, `navigate {"url":"https://d.test/","thread":"th9"}`},
		{"open: not connected", "th1", "BrowserOpen", `{"url":"https://a.test/"}`,
			&fakeIAB{},
			"throw: Browser tools use the Alma app's in-app browser, which is not connected right now." + hint, ""},
		{"open: host error", "th1", "BrowserOpen", `{"url":"https://a.test/"}`,
			&fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) { return 502, iabObj(`{"error":"Page failed"}`) }},
			"throw: Page failed" + hint, `navigate {"url":"https://a.test/","workspace":"ws1","thread":"th1"}`},
		{"open: host error without text", "th1", "BrowserOpen", `{"url":"https://a.test/"}`,
			&fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) { return 400, iabObj(`{"error":""}`) }},
			"throw: In-app browser navigate failed (HTTP 400)." + hint, `navigate {"url":"https://a.test/","workspace":"ws1","thread":"th1"}`},
		{"click: no bound tab, no workspace", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, targets: []any{iabObj(`{"workspaceId":"other"}`)}, reply: ok(`{"success":true}`)},
			`{"success":true}`, `click {"selector":"#a","thread":"th1"}`},
		{"click: bound tab", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, targets: []any{"x", iabObj(`{"workspaceId":"ws1"}`)}, reply: ok(`{}`)},
			`{"success":true}`, `click {"selector":"#a","workspace":"ws1","thread":"th1"}`},
		{"click: page says no", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":false}`)},
			`{"success":false,"error":"Could not click #a"}`, `click {"selector":"#a","thread":"th1"}`},
		{"click: page error text", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":false,"error":"No element"}`)},
			`{"success":false,"error":"No element"}`, `click {"selector":"#a","thread":"th1"}`},
		{"click: success 0 is not false", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":0}`)},
			`{"success":true}`, `click {"selector":"#a","thread":"th1"}`},
		{"click: not connected is a result", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{},
			`{"success":false,"error":"Browser tools use the Alma app's in-app browser, which is not connected right now.` + hint + `"}`, ""},
		{"click: host error is a result", "th1", "BrowserClick", `{"selector":"#a"}`,
			&fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) {
				return 504, iabObj(`{"error":"In-app browser host did not answer click in time."}`)
			}},
			`{"success":false,"error":"In-app browser host did not answer click in time.` + hint + `"}`, `click {"selector":"#a","thread":"th1"}`},
		{"type: pressEnter", "th2", "BrowserType", `{"selector":"#q","text":"hi","pressEnter":true}`,
			&fakeIAB{connected: true, targets: []any{iabObj(`{"workspaceId":"art2"}`)}, reply: ok(`{"success":true}`)},
			`{"success":true}`, `type {"selector":"#q","text":"hi","pressEnter":true,"workspace":"art2","thread":"th2"}`},
		{"type: page says no", "th4", "BrowserType", `{"selector":"#q","text":"hi","pressEnter":false}`,
			&fakeIAB{connected: true, reply: ok(`{"success":false}`)},
			`{"success":false,"error":"Could not type into #q"}`, `type {"selector":"#q","text":"hi","pressEnter":false,"thread":"th4"}`},
		{"eval: a string value as is; trimmed, trailing ; dropped", "th1", "BrowserEval", `{"code":"\u00a0 document.title;; \ufeff"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":true,"value":"T"}`)},
			`{"result":"T"}`, `eval {"code":"document.title","thread":"th1"}`},
		{"eval: a ; before the end stays", "th1", "BrowserEval", `{"code":"a; ;"}`,
			&fakeIAB{connected: true, reply: ok(`{"value":1}`)},
			`{"result":"1"}`, `eval {"code":"a; ","thread":"th1"}`},
		{"eval: an object is stringified with 2 spaces, JS key order", "th2", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, targets: []any{iabObj(`{"workspaceId":"art2"}`)}, reply: ok(`{"value":{"b":[1,{}],"2":null,"a":"\u00e9"}}`)},
			"{\"result\":\"{\\n  \\\"2\\\": null,\\n  \\\"b\\\": [\\n    1,\\n    {}\\n  ],\\n  \\\"a\\\": \\\"é\\\"\\n}\"}",
			`eval {"code":"x","workspace":"art2","thread":"th2"}`},
		{"eval: null is \"null\", absent is empty", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, reply: ok(`{"value":null}`)},
			`{"result":"null"}`, `eval {"code":"x","thread":"th1"}`},
		{"eval: no value", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":true}`)},
			`{"result":""}`, `eval {"code":"x","thread":"th1"}`},
		{"eval: the page threw", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":false,"error":"ReferenceError: x is not defined"}`)},
			`{"result":"","error":"ReferenceError: x is not defined"}`, `eval {"code":"x","thread":"th1"}`},
		{"eval: failed without text", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, reply: ok(`{"success":false,"error":""}`)},
			`{"result":"","error":"Script failed in the page."}`, `eval {"code":"x","thread":"th1"}`},
		{"eval: not connected is a result", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{},
			`{"result":"","error":"Browser tools use the Alma app's in-app browser, which is not connected right now.` + hint + `"}`, ""},
		{"eval: host error is a result", "th1", "BrowserEval", `{"code":"x"}`,
			&fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) { return 500, iabObj(`{}`) }},
			`{"result":"","error":"In-app browser eval failed (HTTP 500).` + hint + `"}`, `eval {"code":"x","thread":"th1"}`},
	}
	for _, c := range cases {
		got := run(c.host, c.thread, c.kind, c.input)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		req := ""
		if len(c.host.got) > 0 {
			req = c.host.got[0]
		}
		if len(c.host.got) > 1 || req != c.req {
			t.Errorf("%s: requests %q, want %q", c.name, c.host.got, c.req)
		}
	}
}

func TestNativeBrowserGate(t *testing.T) {
	tr := &turn{r: &Runner{}, p: &nodebridge.TurnPrepareResponse{}}
	if tr.nativeBrowserFor() != nil {
		t.Fatal("no IAB: Node runs it")
	}
	tr.r.IAB = func() IABHost { return nil }
	if tr.nativeBrowserFor() != nil {
		t.Fatal("no hub yet: Node runs it")
	}
	tr.r.IAB = func() IABHost { return &fakeIAB{} }
	if tr.nativeBrowserFor() == nil {
		t.Fatal("hub: Go runs it")
	}
}
