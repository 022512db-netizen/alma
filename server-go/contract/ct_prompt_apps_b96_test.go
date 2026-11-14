//go:build contract

package contract

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCtPromptAppsExecuteB96 runs POST /api/prompt-apps/:id/execute
// (B96) through the placeholder rules (key order, JS \s, fullwidth
// braces, String() of every JSON type, regex metacharacters, an empty
// key), the inputValues/attachmentCount coercions and the app's thread
// options, with each answer's thread_created. Node, Go and go-proxy share
// one golden; the cases Go leaves to Node (a `$` in a value, an array of
// inputs, a string count) are in it too.
func TestCtPromptAppsExecuteB96(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	n := newB22Norm()
	var lines []string

	exec := func(name string, app map[string]any, body string, ctype bool) {
		t.Helper()
		id := str(app["id"])
		n.add(id, "<app"+strconv.Itoa(len(n.order)+1)+">")
		n.add(str(app["name"]), "<name>")
		cc := newClient(t)
		if ctype {
			cc.hdr.Set("Content-Type", "application/json")
		}
		var raw any
		if body != "" {
			raw = []byte(body)
		}
		mark := ws.mark()
		r := cc.do("POST", "/api/prompt-apps/"+esc(id)+"/execute", raw)
		if r.Status == 201 {
			o := r.Obj()
			tid := str(dig(o, "thread", "id"))
			t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
			n.add(tid)
			n.add(str(dig(o, "execution", "id")))
			n.add(str(dig(o, "thread", "workspaceId")), "<default-ws>")
			ev := ws.waitFor(mark, 5*time.Second, "thread_created", func(m map[string]any) bool {
				return m["type"] == "thread_created" && dig(m, "data", "id") == tid
			})
			lines = append(lines, name+" event: "+n.str(string(mustJSON(ev["data"]))))
		}
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+n.str(strings.TrimSpace(string(r.Body))))
	}
	app := func(template string, extra map[string]any) map[string]any {
		t.Helper()
		x := map[string]any{"promptTemplate": template}
		for k, v := range extra {
			x[k] = v
		}
		return ctPromptApp(t, c, x)
	}

	exec("order", app("{{1}} {{2}} {{a}} {{b}}", nil),
		`{"inputValues":{"b":"B","2":"two","a":"{{b}}","1":"one"},"attachmentCount":0}`, true)
	exec("whitespace", app("[{{\tk\u00a0}}] [{{\u2028k\ufeff}}] [｛｛k}}] [{{k｝｝] [{{ k }] [{{\u200bk}}]", nil),
		`{"inputValues":{"k":"v"}}`, true)
	exec("types", app("{{n}} {{f}} {{e}} {{z}} {{a}} {{o}} {{t}} {{F}} {{s}}", nil),
		`{"inputValues":{"n":null,"f":1.5,"e":1e21,"z":-0,"a":[1,[2,3],null],"o":{"x":1},"t":true,"F":false,"s":""},"attachmentCount":2}`, true)
	exec("metachars", app("{{a+b(c)}} {{[x]}} {{\\d}} {{}} {{ }} {{.}} {{a}}", nil),
		`{"inputValues":{"a+b(c)":"1","[x]":"2","\\d":"3","":"E",".":"dot","a":"A"}}`, true)
	exec("sequential", app("{{x}}", nil), `{"inputValues":{"x":"{{y}}","y":"Y"}}`, true)
	exec("falsy inputs", app("keep {{x}}", nil), `{"inputValues":0,"attachmentCount":null}`, true)
	exec("empty string inputs", app("keep {{x}}", nil), `{"inputValues":"","attachmentCount":false}`, true)
	exec("no inputs", app("keep {{x}}", nil), `{}`, true)
	exec("thread options", app("opts", map[string]any{
		"model": "ct-provider:ct-model", "tools": []any{}, "reasoningEffort": "high", "isIncognito": true,
	}), `{"inputValues":{"x":"1"},"attachmentCount":7}`, true)
	exec("empty model", app("opts", map[string]any{"model": "", "tools": []any{"bash", "read"}}), `{}`, true)
	exec("unicode", app("{{名前}} {{😀}} ｛｛名前｝｝", nil), `{"inputValues":{"名前":"太郎","😀":"smile"}}`, true)

	// Node's: a replacement pattern, an array's indices, a coerced count.
	exec("dollar", app("[{{k}}] [{{j}}]", nil), `{"inputValues":{"k":"$&-$1-$$","j":"$'"}}`, true)
	exec("array inputs", app("{{0}} {{1}}", nil), `{"inputValues":["a","b"]}`, true)
	exec("string count", app("x", nil), `{"attachmentCount":"3"}`, true)
	exec("real count", app("x", nil), `{"attachmentCount":1.5}`, true)

	// route: POST /api/prompt-apps/:id/execute
	missing := map[string]any{"id": "ct-missing-" + uniq("app"), "name": "missing"}
	exec("missing app", missing, `{"inputValues":{"a":"b"}}`, true)

	goldenCompare(t, "prompt_apps_execute_b96.golden", lines)
}
