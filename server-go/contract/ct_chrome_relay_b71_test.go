//go:build contract

package contract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// B71: click, type, read and read-dom, byte for byte. A peer plays a page
// (an AX tree, a DOM, element probes keyed by the script they run); the
// routes' answers and every request the peer saw are recorded in node mode,
// each script as its sha256, so Go must send Node's JS unchanged.

type b71Page struct {
	mu     sync.Mutex
	ax     string // raw reply members for Accessibility.getFullAXTree
	opened bool   // tabs.list shows the tab a click opened
	field  string
	read   string // the Readability eval's value
}

const b71AX = `"result":{"nodes":[
{"nodeId":"1","role":{"value":"RootWebArea"},"name":{"value":"Doc"},"childIds":["2","3","4","5","7"]},
{"nodeId":"2","role":{"value":"button"},"name":{"value":"Go"},"backendDOMNodeId":11,"properties":[{"name":"focused","value":{"value":true}}]},
{"nodeId":"3","role":{"value":"link"},"name":{"value":"Docs"},"backendDOMNodeId":12},
{"nodeId":"4","role":{"value":"textbox"},"name":{"value":""},"value":{"value":"abc"},"backendDOMNodeId":13,"properties":[{"name":"disabled","value":{"value":true}},{"name":"checked","value":{"value":"mixed"}}]},
{"nodeId":"5","role":{"value":"StaticText"},"name":{"value":"x"}},
{"nodeId":"7","role":{"value":"checkbox"},"name":{"value":"` + "Agree \\\"all\\\" terms and conditions of this very long label that keeps going" + `"},"backendDOMNodeId":14,"properties":[{"name":"checked","value":{"value":"true"}},{"name":"expanded","value":{"value":false}}]},
{"nodeId":"6","ignored":true,"role":{"value":"button"},"backendDOMNodeId":15}]}`

const b71DOM = `{"root":{"nodeType":9,"children":[{"nodeType":1,"nodeName":"HTML","backendNodeId":1,"children":[
{"nodeType":1,"nodeName":"BODY","backendNodeId":2,"children":[
{"nodeType":3,"nodeName":"#text"},
{"nodeType":1,"nodeName":"BUTTON","backendNodeId":11,"attributes":["id","go:now","type","submit","class","a b"]},
{"nodeType":1,"nodeName":"A","backendNodeId":12,"attributes":["href","https://d.example/x","target","_blank","aria-label","Docs"]},
{"nodeType":1,"nodeName":"DIV","backendNodeId":3,"shadowRoots":[{"nodeType":11,"children":[{"nodeType":1,"nodeName":"INPUT","backendNodeId":13,"attributes":["name","q","placeholder","Search"]}]}]},
{"nodeType":1,"nodeName":"IFRAME","backendNodeId":4,"contentDocument":{"nodeType":9,"children":[{"nodeType":1,"nodeName":"HTML","backendNodeId":5,"children":[{"nodeType":1,"nodeName":"INPUT","backendNodeId":14,"attributes":["type","checkbox","data-testid","agree"]}]}]}}
]}]}]}}`

var (
	b71Trim = regexp.MustCompile(`"[A-Za-z_$][\w$]*\.trim is not a function"`)
	b71Age  = regexp.MustCompile(`captured \d+s ago`)
)

func b71Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha:" + hex.EncodeToString(h[:6])
}

func (pg *b71Page) handle(p *ctPeer, m map[string]any) {
	id, _ := m["id"].(string)
	method, _ := m["method"].(string)
	if id == "" || method == "" {
		return
	}
	params, _ := m["params"].(map[string]any)
	if tab, _ := params["tabId"].(float64); tab == crBadTab {
		_ = p.send(map[string]any{"id": id, "error": map[string]any{"message": "ct cdp failure"}})
		return
	}
	pg.mu.Lock()
	raw := pg.answer(method, params)
	pg.mu.Unlock()
	idj, _ := json.Marshal(id)
	frame := `{"id":` + string(idj)
	if raw != "" {
		frame += "," + raw
	}
	frame += "}"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = p.conn.Write(ctx, websocket.MessageText, []byte(frame))
}

func b71Val(v string) string { return `"result":{"result":{"type":"object","value":` + v + `}}` }

func (pg *b71Page) answer(method string, params map[string]any) string {
	switch method {
	case "tabs.list":
		if pg.opened {
			return `"result":[{"id":1,"url":"https://a.example/","title":"A"},{"id":2,"url":"https://d.example/x","title":"D"}]`
		}
		return `"result":[{"id":1,"url":"https://a.example/","title":"A"}]`
	case "cdp.send":
	default:
		return `"error":{"message":"ct: unsupported ` + method + `"}`
	}
	cdp, _ := params["method"].(string)
	cp, _ := params["params"].(map[string]any)
	switch cdp {
	case "Accessibility.getFullAXTree":
		return pg.ax
	case "DOM.getDocument":
		return `"result":` + b71DOM
	case "DOM.resolveNode":
		switch cp["backendNodeId"] {
		case 12.0:
			return `"result":{"object":{"objectId":"obj-12"}}`
		case 13.0:
			return `"result":{"object":{"objectId":"obj-13"}}`
		case 14.0:
			return `"error":{"message":"No node with given id found"}`
		}
		return `"result":{"object":{}}`
	case "Runtime.callFunctionOn":
		fn, _ := cp["functionDeclaration"].(string)
		switch {
		case strings.HasPrefix(fn, "function () { return ("):
			if cp["objectId"] == "obj-13" {
				return b71Val(`{"tag":"input","visible":true,"editable":true,"name":"q"}`)
			}
			return b71Val(`{"tag":"a","visible":true,"editable":false,"href":"https://d.example/x","text":"Docs"}`)
		case strings.Contains(fn, "this.click()"):
			pg.opened = true
			return b71Val("true")
		case strings.Contains(fn, "nativeSetter.call(this"):
			pg.field = "abc-hi"
			return b71Val("true")
		case strings.Contains(fn, "this.focus();"):
			return b71Val("true")
		case strings.Contains(fn, "return this.value !== undefined"):
			j, _ := json.Marshal(pg.field)
			return b71Val(string(j))
		}
		return `"error":{"message":"ct: unknown function"}`
	case "Input.dispatchKeyEvent":
		return `"result":{}`
	case "Runtime.evaluate":
	default:
		return `"error":{"message":"ct: unsupported ` + cdp + `"}`
	}
	x, _ := cp["expression"].(string)
	switch {
	case x == "document.title":
		return b71Val(`"A page"`)
	case x == "window.location.href":
		return b71Val(`"https://a.example/"`)
	case strings.Contains(x, "const paths = "):
		return b71Val(`{"html > body:nth-child(1) > a:nth-child(2)":"opacity:0"}`)
	case strings.Contains(x, `querySelectorAll("#hidden")`):
		return b71Val(`{"matchCount":1,"matchedIndex":0,"facts":{"tag":"div","visible":false,"hiddenReason":"display:none"}}`)
	case strings.Contains(x, `querySelectorAll("#q")`):
		return b71Val(`{"matchCount":2,"matchedIndex":0,"facts":{"tag":"input","visible":true,"editable":true}}`)
	case strings.Contains(x, `document.querySelector("#q");`) && strings.Contains(x, "return el ? ("):
		return b71Val(`{"tag":"input","visible":true,"editable":true,"id":"q"}`)
	case strings.Contains(x, "nativeSetter.call(el, "):
		pg.field = "old hi"
		return b71Val(`{"success":true}`)
	case strings.Contains(x, `document.querySelector("#q");`) && strings.Contains(x, "el.focus();"):
		return b71Val(`{"success":true,"isContentEditable":false,"isInput":true}`)
	case strings.Contains(x, `document.querySelector("#q");`) && strings.Contains(x, "return el.value !== undefined"):
		j, _ := json.Marshal(pg.field)
		return b71Val(string(j))
	case strings.Contains(x, "new Readability("):
		return b71Val(pg.read)
	case strings.Contains(x, "window.Readability = module.exports"):
		return `"result":{"result":{"type":"undefined"}}`
	case strings.Contains(x, "const pick = () =>"):
		return b71Val(`"<main><h1>T</h1><p>body</p></main>"`)
	case strings.Contains(x, "results.join("):
		return b71Val(`"a \"x\" [button]"`)
	}
	return `"result":{"result":{"type":"object","subtype":"null","value":null}}`
}

// b71Params prints a request's params with each script as its hash.
func b71Params(v any) string {
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, e := range x {
				if s, ok := e.(string); ok && (k == "expression" || k == "functionDeclaration") {
					out[k] = b71Hash(s)
					continue
				}
				out[k] = walk(e)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = walk(e)
			}
			return out
		}
		return v
	}
	b, _ := json.Marshal(walk(v))
	return string(b)
}

func TestCtChromeRelayB71(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	pg := &b71Page{ax: b71AX, read: `{"title":"Art","content":"<p>x <b>y</b></p>"}`}
	p := peerDial(t, "/ws/browser-relay?token="+crToken(c), pg.handle)
	eventually(t, 5*time.Second, "relay connected", func() bool { return crConnected(c) })
	t.Cleanup(func() {
		p.close()
		eventually(t, 5*time.Second, "relay disconnected", func() bool { return !crConnected(c) })
	})
	rec := &b32Rec{}
	reqs := func() []map[string]any {
		return p.received(func(m map[string]any) bool { _, ok := m["id"]; return ok })
	}
	mark := len(reqs())
	call := func(label, path string, body any) {
		t.Helper()
		var res *ctResp
		if s, ok := body.(string); ok {
			res = b33Raw(t, c, "POST", path, "application/json", s)
		} else {
			res = c.post(path, body)
		}
		// A TypeError names the bundle's minified variable; a ref's age
		// follows the clock; Express's error page carries the bundle's stack.
		res.Body = b71Trim.ReplaceAll(res.Body, []byte(`"<VAR>.trim is not a function"`))
		res.Body = b71Age.ReplaceAll(res.Body, []byte(`captured <N>s ago`))
		if m := b34HTMLErr.FindSubmatch(res.Body); m != nil {
			res.Body = append([]byte("<html error> "), m[1]...)
		}
		rec.resp(label, res, false)
		// The settle loop's polls follow the clock: a run of identical
		// requests is one line.
		prev := ""
		for _, m := range reqs()[mark:] {
			l := "  > " + str(m["method"]) + " " + b71Params(m["params"])
			if l != prev {
				rec.line("%s", l)
			}
			prev = l
		}
		mark = len(reqs())
	}
	set := func(fn func()) { pg.mu.Lock(); fn(); pg.mu.Unlock() }

	// route: POST /api/chrome-relay/read-dom
	call("read-dom", "/api/chrome-relay/read-dom", map[string]any{"tabId": 1})
	// route: POST /api/chrome-relay/click
	call("click ref opens tab", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "e1"})
	set(func() { pg.opened = false })
	call("click ref gone", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": " e0 "})
	call("click ref resolve fails", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "e3"})
	call("click ref unknown", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "e9"})
	call("click ref other tab", "/api/chrome-relay/click", map[string]any{"tabId": 2, "selector": "e1"})
	call("click hidden", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "#hidden"})
	call("click two matches", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "#q"})
	call("click none", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "#none"})
	call("click null", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": nil})
	call("click number", "/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": 5})
	call("click no body", "/api/chrome-relay/click", nil)
	// route: POST /api/chrome-relay/type
	call("type selector", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#q", "text": "hi"})
	call("type enter", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#q", "text": "hi", "pressEnter": true})
	call("type ref", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "e2", "text": "-hi"})
	call("type ref gone", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "e0", "text": "x"})
	call("type none", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#none", "text": "x"})
	call("type number", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": 5, "text": "x"})
	call("type no text", "/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#q"})
	call("type no body", "/api/chrome-relay/type", nil)
	// route: POST /api/chrome-relay/read
	call("read", "/api/chrome-relay/read", map[string]any{"tabId": 1})
	call("read again (bundle cached)", "/api/chrome-relay/read", map[string]any{"tabId": 1})
	for _, v := range []string{`{"content":""}`, `null`, `{"title":5,"content":"<p>a</p>"}`, `"str"`} {
		set(func() { pg.read = v })
		call("read "+v, "/api/chrome-relay/read", map[string]any{"tabId": 1})
	}
	// read-dom: AX answers that fall back to the JS walk, or reshape the tree.
	for _, ax := range []string{`"error":{"message":"no ax"}`, `"result":null`, `"result":{"nodes":5}`, `"result":{"nodes":[]}`,
		`"result":{"nodes":[{"nodeId":"1","role":{"value":"button"},"name":{"value":"B"},"backendDOMNodeId":11,"properties":"str"}]}`,
		`"result":{"nodes":[{"nodeId":"1","role":{"value":"WebArea"},"childIds":["9"]}]}`,
		`"result":{"nodes":[{"nodeId":"1","role":{"value":"link"},"name":{"value":"L"}}]}`} {
		set(func() { pg.ax = ax })
		call("read-dom ax "+ax, "/api/chrome-relay/read-dom", map[string]any{"tabId": 1})
	}
	set(func() { pg.ax = b71AX })
	call("read-dom no tab", "/api/chrome-relay/read-dom", map[string]any{})
	call("read-dom bad json", "/api/chrome-relay/read-dom", `{"tabId":1,`)
	goldenCompare(t, "chrome-relay-b71.golden.txt", rec.lines)
}
