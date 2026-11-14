package chromerelay

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// page answers the hub's requests from a fake extension: fn gets the
// request method (or the CDP method for cdp.send) and its params and
// returns the result JSON, or "!msg" for an error.
type page struct {
	mu    sync.Mutex
	calls []string
}

func (p *page) serve(e *ext, fn func(method string, params *jsonx.Object) string) {
	for {
		m, err := e.read()
		if err != nil {
			return
		}
		id, _ := m.Val("id").(string)
		method, _ := m.Val("method").(string)
		params, _ := jsonx.AsObject(m.Val("params"))
		if method == "cdp.send" {
			method, _ = params.Val("method").(string)
			params, _ = jsonx.AsObject(params.Val("params"))
		}
		p.mu.Lock()
		p.calls = append(p.calls, method)
		p.mu.Unlock()
		res := fn(method, params)
		if strings.HasPrefix(res, "!") {
			e.send(`{"id":"` + id + `","error":{"message":` + jsonx.MarshalString(res[1:]) + `}}`)
		} else {
			e.send(`{"id":"` + id + `","result":` + res + `}`)
		}
	}
}

func (p *page) list() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := strings.Join(p.calls, ",")
	p.calls = nil
	return s
}

func expr(params *jsonx.Object) string { s, _ := params.Val("expression").(string); return s }

func value(v string) string { return `{"result":{"type":"object","value":` + v + `}}` }

const axTree = `{"nodes":[
{"nodeId":"1","role":{"value":"RootWebArea"},"name":{"value":"Doc"},"childIds":["2","3","4","5"]},
{"nodeId":"2","role":{"value":"button"},"name":{"value":"Go"},"backendDOMNodeId":11,"properties":[{"name":"focused","value":{"value":true}}]},
{"nodeId":"3","role":{"value":"link"},"name":{"value":"Docs"},"backendDOMNodeId":12},
{"nodeId":"4","role":{"value":"textbox"},"name":{"value":""},"value":{"value":"abc"},"backendDOMNodeId":13,"properties":[{"name":"disabled","value":{"value":true}}]},
{"nodeId":"5","role":{"value":"StaticText"},"name":{"value":"x"}},
{"nodeId":"6","ignored":{"value":true},"role":{"value":"button"}}]}`

const domTree = `{"root":{"nodeType":9,"children":[{"nodeType":1,"nodeName":"HTML","backendNodeId":1,"children":[
{"nodeType":1,"nodeName":"BODY","backendNodeId":2,"children":[
{"nodeType":3,"nodeName":"#text"},
{"nodeType":1,"nodeName":"BUTTON","backendNodeId":11,"attributes":["id","go:now","type","submit"]},
{"nodeType":1,"nodeName":"A","backendNodeId":12,"attributes":["href","https://d.example/x","target","_blank","aria-label","Docs"]},
{"nodeType":1,"nodeName":"DIV","backendNodeId":3,"shadowRoots":[{"nodeType":11,"children":[{"nodeType":1,"nodeName":"INPUT","backendNodeId":13,"attributes":["name","q"]}]}]}
]}]}]}}`

func TestB71ReadDomClickType(t *testing.T) {
	settlePoll, settleFor = time.Millisecond, 20*time.Millisecond
	f := newFixture(t, Config{})
	e := connected(t, f)
	p := &page{}
	var mu sync.Mutex
	tabs := `[{"id":1,"url":"https://a.example/","title":"A"}]`
	field := ""
	go p.serve(e, func(method string, params *jsonx.Object) string {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case "Accessibility.getFullAXTree":
			return axTree
		case "DOM.getDocument":
			if params.Val("depth") != -1.0 || params.Val("pierce") != true {
				t.Errorf("getDocument %s", jsonx.MarshalString(params))
			}
			return domTree
		case "tabs.list":
			return tabs
		case "DOM.resolveNode":
			if params.Val("backendNodeId") == 12.0 {
				return `{"object":{"objectId":"obj-12"}}`
			}
			return `{"object":{}}`
		case "Runtime.callFunctionOn":
			fn, _ := params.Val("functionDeclaration").(string)
			switch {
			case strings.Contains(fn, "facts"):
				return value(`{"tag":"a","visible":true,"editable":false,"href":"https://d.example/x","text":"Docs"}`)
			case strings.Contains(fn, "this.click()"):
				tabs = `[{"id":1,"url":"https://a.example/","title":"A"},{"id":2,"url":"https://d.example/x","title":"D"}]`
				return value("true")
			}
			return "!unexpected function"
		case "Runtime.evaluate":
			x := expr(params)
			switch {
			case x == "document.title":
				return value(`"A page"`)
			case x == "window.location.href":
				return value(`"https://a.example/"`)
			case strings.Contains(x, "const paths = "):
				if !strings.Contains(x, `["html > body:nth-child(1) > button:nth-child(1)","html > body:nth-child(1) > a:nth-child(2)"]`) {
					t.Errorf("probe paths: %s", x[strings.Index(x, "const paths"):][:200])
				}
				return value(`{"html > body:nth-child(1) > a:nth-child(2)":"opacity:0"}`)
			case strings.Contains(x, "querySelectorAll(\"#q\")"):
				return value(`{"matchCount":2,"matchedIndex":1,"facts":{"tag":"input","visible":true,"editable":true}}`)
			case strings.Contains(x, "const el = document.querySelector(\"#q\");\n                            return el ? ("):
				return value(`{"tag":"input","visible":true,"editable":true,"id":"q"}`)
			case strings.Contains(x, "el.focus();"):
				return value(`{"success":true,"isContentEditable":false,"isInput":true}`)
			case strings.Contains(x, "nativeSetter.call(el, \"hi\")"):
				field = "old hi"
				return value(`{"success":true}`)
			case strings.Contains(x, "return el.value !== undefined"):
				return value(jsonx.MarshalString(field))
			}
			return value("null")
		}
		return "!unsupported " + method
	})

	dom, err := f.hub.ReadDom(1.0)
	if err != nil {
		t.Fatal(err)
	}
	want := "  e0 button \"Go\" <button#go:now> type=submit sel=#go\\:now [focused]\n" +
		"  e1 link \"Docs\" <a> href=https://d.example/x target=_blank sel=a[aria-label=\"Docs\"] [hidden: opacity:0]\n" +
		"  e2 textbox val=\"abc\" <input> name=q sel=input[name=\"q\"] [disabled]\n"
	if got := dom.Val("elements"); got != want {
		t.Fatalf("elements:\n%v\nwant:\n%s", got, want)
	}
	if dom.Val("title") != "A page" || dom.Val("url") != "https://a.example/" || dom.Val("usage") != readDomUsage {
		t.Fatal(jsonx.MarshalString(dom))
	}
	if c := p.list(); c != "Accessibility.getFullAXTree,DOM.getDocument,Runtime.evaluate,Runtime.evaluate,Runtime.evaluate" {
		t.Fatal(c)
	}

	// e1 resolves; the click opens a tab.
	cl, err := f.hub.Click(1.0, "e1", undefinedV, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonx.MarshalString(cl); got != `{"success":true,"selector":"e1","element":{"tag":"a","visible":true,"editable":false,"href":"https://d.example/x","text":"Docs"},"matchCount":1,"matchedIndex":0,"openedTabs":[{"id":2,"url":"https://d.example/x","title":"D"}],"note":"This click opened 1 new tab(s). They are NOT attached to Alma — ask the user to attach one via the Alma extension before trying to read or drive it."}` {
		t.Fatal(got)
	}
	p.list()
	// e0's node is gone; e9 was never listed; tab 2 has no snapshot.
	cl, _ = f.hub.Click(1.0, " e0 ", undefinedV, undefinedV)
	if s, _ := cl.Val("error").(string); !strings.HasPrefix(s, `Ref " e0 " (button "Go") no longer exists in the page — it was captured 0s ago`) {
		t.Fatal(jsonx.MarshalString(cl))
	}
	cl, _ = f.hub.Click(1.0, "e9", undefinedV, undefinedV)
	if s, _ := cl.Val("error").(string); s != `Ref "e9" was not in the last ChromeRelayReadDom of this tab (it listed 3 refs). Re-read the DOM and use a ref from that output.` {
		t.Fatal(s)
	}
	ty, _ := f.hub.Type(2.0, "e0", "x", undefinedV)
	if got := jsonx.MarshalString(ty); !strings.HasPrefix(got, `{"success":false,"reason":"ref_unresolved","error":"Ref \"e0\" is not known for this tab`) {
		t.Fatal(got)
	}
	cl, _ = f.hub.Click(1.0, nil, undefinedV, undefinedV)
	if got := jsonx.MarshalString(cl); got != `{"success":false,"selector":null,"error":"Cannot read properties of null (reading 'trim')"}` {
		t.Fatal(got)
	}
	// A selector that matches twice, index 1.
	cl, _ = f.hub.Click(1.0, "#q", 1.0, undefinedV)
	if n, _ := cl.Val("note").(string); cl.Val("success") != true || n != "#q matched 2 elements; clicked index 1. Pass index to choose another, or use a ref from ChromeRelayReadDom." {
		t.Fatal(jsonx.MarshalString(cl))
	}

	ty, err = f.hub.Type(1.0, "#q", "hi", undefinedV)
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonx.MarshalString(ty); got != `{"success":true,"target":{"tag":"input","visible":true,"editable":true,"id":"q"},"value":"old hi","note":"The field now reads \"old hi\" — the text was appended to existing content rather than replacing it."}` {
		t.Fatal(got)
	}
	ty, _ = f.hub.Type(1.0, "#none", "hi", true)
	if ty.Val("reason") != "not_found" {
		t.Fatal(jsonx.MarshalString(ty))
	}
	ty, _ = f.hub.Type(1.0, 5.0, "hi", true)
	if got := jsonx.MarshalString(ty); got != `{"success":false,"reason":"exception","error":"selector.trim is not a function"}` {
		t.Fatal(got)
	}
}

func TestB71ReadDomFallbackAndRead(t *testing.T) {
	var html any
	f := newFixture(t, Config{Markdown: &Markdown{
		Convert: func(_ context.Context, h any) (string, error) {
			html = h
			if h == "boom" {
				return "", errors.New("turndown threw")
			}
			return strings.Repeat("é", maxMarkdownChars+1), nil
		},
		Readability: func(context.Context) (string, error) { return "/*R*/", nil },
	}})
	e := connected(t, f)
	p := &page{}
	content := `{"title":"Art","content":"<p>x</p>"}`
	go p.serve(e, func(method string, params *jsonx.Object) string {
		if method == "Accessibility.getFullAXTree" {
			return "!no ax"
		}
		x := expr(params)
		switch {
		case strings.HasPrefix(x, "(() => { const module"):
			if x != "(() => { const module = { exports: {} }; const exports = module.exports; /*R*/ window.Readability = module.exports || exports; })();" {
				t.Errorf("bundle %q", x)
			}
			return value("null")
		case strings.Contains(x, "new Readability(clone)"):
			return value(content)
		case strings.Contains(x, "const pick = () =>"):
			return value(`"boom"`)
		case strings.Contains(x, "results.join('\\n')"):
			return value(`"a \"x\""`)
		case x == "document.title":
			return value(`"T"`)
		case x == "window.location.href":
			return `{"result":{}}`
		}
		return "!unexpected"
	})
	dom, err := f.hub.ReadDom(1.0)
	if err != nil {
		t.Fatal(err)
	}
	if got := jsonx.MarshalString(dom); got != `{"url":"","title":"T","elements":"a \"x\""}` {
		t.Fatal(got)
	}
	r, err := f.hub.ReadContent(context.Background(), 1.0)
	if err != nil {
		t.Fatal(err)
	}
	md, _ := r.Val("markdown").(string)
	if html != "<p>x</p>" || r.Val("title") != "Art" || r.Val("truncated") != true || md != strings.Repeat("é", maxMarkdownChars)+"\n..." {
		t.Fatal(html, r.Val("title"), r.Val("truncated"), len(md))
	}
	content = `{"content":""}`
	if _, err := f.hub.ReadContent(context.Background(), 1.0); err == nil || err.Error() != "turndown threw" || html != "boom" {
		t.Fatal(err, html)
	}
}

func TestB71Helpers(t *testing.T) {
	if got := cssIdent("a.b:c-d_é"); got != `a\.b\:c-d_\é` {
		t.Fatal(got)
	}
	if got := describeElement(mustObj(`{"tag":"a","id":"x","text":"` + strings.Repeat("t", 70) + `","href":"/h"}`)); got != `<a#x> "`+strings.Repeat("t", 60)+`" href=/h` {
		t.Fatal(got)
	}
	if describeElement(undefinedV) != "unknown element" {
		t.Fatal("undefined")
	}
	for v, want := range map[any]string{"e1": "", " e12\n": "", "e": "", 3.0: "selector.trim is not a function"} {
		_, err := isRef(v)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%v: %q", v, got)
		}
	}
	if ok, _ := isRef(" e12\n"); !ok {
		t.Fatal("trimmed ref")
	}
	if mapKey(0.0) != mapKey(-1*0.0) || mapKey(1.0) == mapKey("1") {
		t.Fatal("mapKey")
	}
}

func mustObj(s string) *jsonx.Object {
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		panic(err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}
