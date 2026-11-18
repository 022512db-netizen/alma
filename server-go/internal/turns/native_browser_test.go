package turns

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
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

// The ops that make more than one request: back, forward, reload (each then
// reads info), readDom, read; and close, which makes none.
func TestNativeBrowserPage(t *testing.T) {
	db := browserTestDB(t)
	sc := browserScripts()
	readCode := "({ url: location.href, title: document.title, html: " + jsTrim(sc.MainContent) + " })"
	long := strings.Repeat("a", browserMaxMarkdown-1) + "😀b"
	hint := " " + nativeBrowserHint
	type rep struct {
		status int
		body   string
	}
	cases := []struct {
		name, kind string
		replies    map[string]rep
		want       string
		reqs       []string
	}{
		{"back", "BrowserBack", map[string]rep{"back": {200, `{"success":true}`}, "info": {200, `{"url":"https://a.test/1","title":"One"}`}},
			`{"success":true,"url":"https://a.test/1","title":"One"}`, []string{`back {"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"back: no history (no settle wait)", "BrowserBack", map[string]rep{"back": {200, `{"success":false}`}, "info": {200, `{"url":5}`}},
			`{"success":false,"url":"","title":""}`, []string{`back {"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"forward", "BrowserForward", map[string]rep{"forward": {200, `[]`}, "info": {200, `{"url":"u","title":"t"}`}},
			`{"success":true,"url":"u","title":"t"}`, []string{`forward {"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"forward: host error throws", "BrowserForward", map[string]rep{"forward": {500, `{"error":"Tab gone"}`}},
			"throw: Tab gone" + hint, []string{`forward {"thread":"th1"}`}},
		{"back: info error throws", "BrowserBack", map[string]rep{"back": {200, `{}`}, "info": {504, `{}`}},
			"throw: In-app browser info failed (HTTP 504)." + hint, []string{`back {"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"reload", "BrowserReload", map[string]rep{"reload": {200, `{"success":false}`}, "info": {200, `{"url":"u","title":"t"}`}},
			`{"url":"u","title":"t"}`, []string{`reload {"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"close: no request", "BrowserClose", nil, `{"closed":true}`, nil},
		{"readDom: a string as is", "BrowserReadDom", map[string]rep{"eval": {200, `{"success":true,"value":"[]x"}`}, "info": {200, `{"url":"u","title":"t"}`}},
			`{"url":"u","title":"t","elements":"[]x"}`, []string{`eval {"code":` + jsonx.MarshalString(jsTrim(sc.ReadDom)) + `,"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"readDom: no value is []", "BrowserReadDom", map[string]rep{"eval": {200, `{}`}, "info": {200, `{}`}},
			`{"url":"","title":"","elements":"[]"}`, []string{`eval {"code":` + jsonx.MarshalString(jsTrim(sc.ReadDom)) + `,"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"readDom: other values are stringified", "BrowserReadDom", map[string]rep{"eval": {200, `{"value":[{"tag":"a"}]}`}, "info": {200, `{}`}},
			`{"url":"","title":"","elements":"[\n  {\n    \"tag\": \"a\"\n  }\n]"}`, []string{`eval {"code":` + jsonx.MarshalString(jsTrim(sc.ReadDom)) + `,"thread":"th1"}`, `info {"thread":"th1"}`}},
		{"readDom: the page threw", "BrowserReadDom", map[string]rep{"eval": {200, `{"success":false}`}},
			"throw: Script failed in the page.", []string{`eval {"code":` + jsonx.MarshalString(jsTrim(sc.ReadDom)) + `,"thread":"th1"}`}},
		{"read", "BrowserRead", map[string]rep{"eval": {200, `{"value":{"url":"u","title":"t","html":"<h1>Hi</h1><p>a  <b>b</b></p>\n\n\n<p>c</p>"}}`}},
			`{"url":"u","title":"t","markdown":"# Hi\n\na **b**\n\nc","truncated":false}`, []string{`eval {"code":` + jsonx.MarshalString(readCode) + `,"thread":"th1"}`}},
		{"read: not an object", "BrowserRead", map[string]rep{"eval": {200, `{"value":[1]}`}},
			`{"url":"","title":"","markdown":"","truncated":false}`, []string{`eval {"code":` + jsonx.MarshalString(readCode) + `,"thread":"th1"}`}},
		{"read: cut at 60000 UTF-16 units", "BrowserRead", map[string]rep{"eval": {200, `{"value":{"html":` + jsonx.MarshalString(strings.Repeat("a", browserMaxMarkdown)+"b") + `}}`}},
			`{"url":"","title":"","markdown":"` + strings.Repeat("a", browserMaxMarkdown) + `\n...","truncated":true}`, []string{`eval {"code":` + jsonx.MarshalString(readCode) + `,"thread":"th1"}`}},
		{"screenshot", "BrowserScreenshot", map[string]rep{"screenshot": {200, `{"title":"T","image_base64":"iVBORw0","height":720,"width":1280.5,"url":"u"}`}},
			`{"success":true,"image_base64":"iVBORw0","width":1280.5,"height":720,"url":"u","title":"T"}`, []string{`screenshot {"thread":"th1"}`}},
		{"screenshot: sizes not numbers are left out", "BrowserScreenshot", map[string]rep{"screenshot": {200, `{"image_base64":"x","width":"1","url":3}`}},
			`{"success":true,"image_base64":"x","url":"","title":""}`, []string{`screenshot {"thread":"th1"}`}},
		{"screenshot: no image", "BrowserScreenshot", map[string]rep{"screenshot": {200, `{"image_base64":"","error":"Tab hidden"}`}},
			`{"success":false,"error":"Tab hidden"}`, []string{`screenshot {"thread":"th1"}`}},
		{"screenshot: no image, no error", "BrowserScreenshot", map[string]rep{"screenshot": {200, `{"image_base64":5}`}},
			`{"success":false,"error":"The in-app browser returned no screenshot."}`, []string{`screenshot {"thread":"th1"}`}},
		{"screenshot: the host's error is the result's", "BrowserScreenshot", map[string]rep{"screenshot": {502, `{}`}},
			`{"success":false,"error":"In-app browser screenshot failed (HTTP 502).` + hint + `"}`, []string{`screenshot {"thread":"th1"}`}},
		{"read: a cut through a surrogate pair goes to Node", "BrowserRead", map[string]rep{"eval": {200, `{"value":{"html":` + jsonx.MarshalString(long) + `}}`}},
			"throw: " + errNativeFallback.Error(), []string{`eval {"code":` + jsonx.MarshalString(readCode) + `,"thread":"th1"}`}},
	}
	for _, c := range cases {
		h := &fakeIAB{connected: true, reply: func(op string, _ *jsonx.Object) (int, any) {
			r, ok := c.replies[op]
			if !ok {
				t.Fatalf("%s: unexpected op %s", c.name, op)
			}
			return r.status, iabObj(r.body)
		}}
		b := &nativeBrowser{host: h, thread: "th1", db: db}
		v, err := browserRun(context.Background(), b, c.kind, jsjson.NewObject())
		got := ""
		if err != nil {
			got = "throw: " + err.Error()
		} else {
			got = jsjson.MarshalString(v)
		}
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		if strings.Join(h.got, "\n") != strings.Join(c.reqs, "\n") {
			t.Errorf("%s: requests\n got %q\nwant %q", c.name, h.got, c.reqs)
		}
	}
}

// The settle wait: back, forward and reload wait before info; a stopped turn
// ends the wait.
func TestNativeBrowserSettle(t *testing.T) {
	h := &fakeIAB{connected: true, reply: func(string, *jsonx.Object) (int, any) { return 200, iabObj(`{}`) }}
	b := &nativeBrowser{host: h, thread: "", settle: 150 * time.Millisecond}
	for _, kind := range []string{"BrowserBack", "BrowserForward", "BrowserReload"} {
		start := time.Now()
		if _, err := browserRun(context.Background(), b, kind, jsjson.NewObject()); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d < 150*time.Millisecond {
			t.Errorf("%s: returned after %v, before the settle wait", kind, d)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.got = nil
	if _, err := browserRun(ctx, b, "BrowserReload", jsjson.NewObject()); err == nil {
		t.Error("a stopped turn still waited and read the page")
	}
	if len(h.got) != 1 {
		t.Errorf("requests after a stop: %q", h.got)
	}
}

func TestNativeBrowserScreenshotDisconnected(t *testing.T) {
	b := &nativeBrowser{host: &fakeIAB{}, thread: "th1"}
	v, err := browserRun(context.Background(), b, "BrowserScreenshot", jsjson.NewObject())
	want := `{"success":false,"error":"Browser tools use the Alma app's in-app browser, which is not connected right now. ` + nativeBrowserHint + `"}`
	if err != nil || jsjson.MarshalString(v) != want {
		t.Errorf("got %v %v", jsjson.MarshalString(v), err)
	}
}

// browserScreenshotTool's toModelOutput (browser.ts).
func TestBrowserScreenshotModelOutput(t *testing.T) {
	yes, no := true, false
	obj := func(s string) any {
		v, err := jsjson.Decode([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	png := obj(`{"success":true,"image_base64":"iVBORw0","width":1280,"height":720.5,"url":"u","title":"T"}`)
	caption := "Browser screenshot (1280x720.5) - T (u)"
	wire := func(mo provider.ToolResultOutput) string {
		if mo.Type != "content" {
			return mo.Type + ":" + mo.Value.(string)
		}
		var parts []string
		for _, c := range mo.Content {
			parts = append(parts, c.Type+":"+c.Text+c.Data.Data+"|"+c.MediaType)
		}
		return "content:" + strings.Join(parts, ",")
	}
	cases := []struct {
		name   string
		out    any
		vision *bool
		want   string
	}{
		{"vision: the image (PNG)", png, &yes, "content:text:" + caption + "|,file:iVBORw0|image/png"},
		{"vision: JPEG", obj(`{"success":true,"image_base64":"/9j/4A"}`), &yes, "content:text:Browser screenshot (undefinedxundefined) - undefined (undefined)|,file:/9j/4A|image/jpeg"},
		{"null values", obj(`{"success":1,"image_base64":"x","width":null,"height":true,"title":"","url":"u"}`), &yes, "content:text:Browser screenshot (nullxtrue) -  (u)|,file:x|image/jpeg"},
		{"no vision", png, &no, "text:" + caption + "\n" + toolImageNoticeUnsupported},
		{"vision unknown", png, nil, "text:" + caption + "\n" + toolImageNoticeUnconfirmed},
		{"failure", obj(`{"success":false,"error":"Tab gone"}`), &yes, "text:Tab gone"},
		{"success without an image", obj(`{"success":true,"image_base64":""}`), &yes, "text:Screenshot failed"},
		{"the vision gate's reason", "Image inspection is unavailable", &no, "text:Image inspection is unavailable"},
	}
	for _, c := range cases {
		if got := wire(browserScreenshotModelOutput(c.out, c.vision)); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}
