//go:build z3real

package app

// The WebKit CDP subset and emulation on a real engine (WKWebView,
// WebKitGTK): go test -tags z3real -run Z3Real ./internal/app. mygo runs
// on the main thread; the tests run beside it.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var z3RealView *mygo.WebView
var z3RealSess *mygo.Session
var z3RealWin *mygo.Window // bp_sleep_z3real_test.go

func TestMain(m *testing.M) {
	code := 1
	mygo.App.WhenReady(func() {
		var view *mygo.WebView
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "z3real", Width: 900, Height: 700,
			Content: ui.View(func(c *ui.Context) {
				if view != nil {
					ui.WebView(c, view).Grow(1)
				}
			}),
		})
		z3RealSess = mygo.NewEphemeralSession()
		v, err := win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Session: z3RealSess}})
		if err != nil {
			fmt.Println("web view:", err)
			mygo.App.Quit()
			return
		}
		view = v
		z3RealWin = win
		win.Invalidate()
		z3RealView = v
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Println(err)
	}
	os.Exit(code)
}

const z3RealPage = `<!doctype html><html><head><title>Z3</title><style>
body{margin:0;font:14px sans-serif}
#box{position:absolute;left:300px;top:300px;width:200px;height:200px;padding:5px;border:2px solid #000;margin:3px;background:rgb(200,220,230)}
@media (prefers-color-scheme: dark){#box{color:rgb(1,2,3)}}
@media print{#box{outline-color:rgb(4,5,6)}}
@media (pointer: coarse){#box{text-decoration-color:rgb(7,8,9)}}
</style></head><body><input id=in value=x><button id=btn>Go now</button><input type=file id=f><h2>Head</h2>
<div id=box class="a b">box</div><div id=gone>bye</div>
<script>window.__t=[];for(const t of ['touchstart','touchend','mousedown','click'])document.addEventListener(t,e=>__t.push(t+':'+(e.target.id||'')+':'+e.isTrusted),true)</script>
</body></html>`

func z3RealSetup(t *testing.T) (*App, brIabTarget, string) {
	t.Helper()
	if z3RealView == nil {
		t.Fatal("no web view")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(z3RealPage))
	}))
	t.Cleanup(srv.Close)
	b := brIabTarget{tab: &bpTab{id: "z3real-" + t.Name()}, page: brIabView{z3RealView}, sess: z3RealSess}
	z3RealLoad(t, b, srv.URL+"/")
	return &App{}, b, srv.URL + "/"
}

func z3RealLoad(t *testing.T, b brIabTarget, u string) {
	t.Helper()
	if u != "" {
		if err := b.page.LoadURL(u); err != nil {
			t.Fatal(err)
		}
	} else {
		b.page.Reload()
	}
	time.Sleep(300 * time.Millisecond)
	for i := 0; i < 100; i++ {
		if v, _ := b.page.Eval(`document.readyState==='complete'&&!!document.getElementById('box')&&!window.__z3seen`); v == true {
			_, _ = b.page.Eval(`window.__z3seen=1`)
			time.Sleep(200 * time.Millisecond)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("page did not load")
}

func z3RealCDP(t *testing.T, a *App, b brIabTarget, method string, params map[string]any) map[string]any {
	t.Helper()
	res, err := z3RealTry(a, b, method, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return res
}

func z3RealTry(a *App, b brIabTarget, method string, params map[string]any) (map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	res, ok, err := a.z3CDPWebKit(b, method, params)
	if !ok {
		return nil, fmt.Errorf("%s not answered", method)
	}
	if err != nil {
		return nil, err
	}
	m, _ := res.(map[string]any)
	return m, nil
}

func z3RealJS(t *testing.T, b brIabTarget, js string) any {
	t.Helper()
	v, err := brIabEval(b.page, js)
	if err != nil {
		t.Fatalf("%s: %v", js, err)
	}
	return v
}

func TestZ3RealRuntime(t *testing.T) {
	a, b, _ := z3RealSetup(t)
	ev := func(p map[string]any) map[string]any {
		return z3RealCDP(t, a, b, "Runtime.evaluate", p)
	}
	if r := ev(map[string]any{"expression": "6*7"})["result"].(map[string]any); r["value"] != 42.0 || r["type"] != "number" {
		t.Fatalf("6*7: %v", r)
	}
	if r := ev(map[string]any{"expression": "return (6*7)"})["result"].(map[string]any); r["value"] != 42.0 {
		t.Fatalf("statements: %v", r)
	}
	obj := ev(map[string]any{"expression": "({a:1,b:[2]})"})["result"].(map[string]any)
	if obj["type"] != "object" || obj["objectId"] == nil || obj["value"] != nil {
		t.Fatalf("object: %v", obj)
	}
	if r := ev(map[string]any{"expression": "({a:1})", "returnByValue": true})["result"].(map[string]any); fmt.Sprint(r["value"]) != "map[a:1]" {
		t.Fatalf("byValue: %v", r)
	}
	if r := ev(map[string]any{"expression": "Promise.resolve(5)", "awaitPromise": true})["result"].(map[string]any); r["value"] != 5.0 {
		t.Fatalf("await: %v", r)
	}
	if r := ev(map[string]any{"expression": "Promise.resolve(5)"})["result"].(map[string]any); r["subtype"] != "promise" {
		t.Fatalf("promise: %v", r)
	}
	if r := ev(map[string]any{"expression": "1n<<70n"})["result"].(map[string]any); r["unserializableValue"] != "1180591620717411303424n" {
		t.Fatalf("bigint: %v", r)
	}
	if r := ev(map[string]any{"expression": "(()=>{throw new TypeError('boom')})()"}); r["exceptionDetails"] == nil || !strings.Contains(fmt.Sprint(r["result"]), "boom") {
		t.Fatalf("throw: %v", r)
	}
	if r := ev(map[string]any{"expression": "document.body"})["result"].(map[string]any); r["subtype"] != "node" || r["description"] != "body" {
		t.Fatalf("node: %v", r)
	}
	// callFunctionOn with this and arguments, getProperties, release.
	r := z3RealCDP(t, a, b, "Runtime.callFunctionOn", map[string]any{
		"objectId": obj["objectId"], "functionDeclaration": "function(x, o){ return this.a + x + o.b[0] }",
		"arguments": []any{map[string]any{"value": 10}, map[string]any{"objectId": obj["objectId"]}}, "returnByValue": true,
	})
	if r["result"].(map[string]any)["value"] != 13.0 {
		t.Fatalf("callFunctionOn: %v", r)
	}
	props := z3RealCDP(t, a, b, "Runtime.getProperties", map[string]any{"objectId": obj["objectId"], "ownProperties": true})
	if s := fmt.Sprint(props["result"]); !strings.Contains(s, "name:a") || !strings.Contains(s, "name:b") || props["internalProperties"] == nil {
		t.Fatalf("getProperties: %v", props)
	}
	z3RealCDP(t, a, b, "Runtime.releaseObject", map[string]any{"objectId": obj["objectId"]})
	if _, err := z3RealTry(a, b, "Runtime.callFunctionOn", map[string]any{"objectId": obj["objectId"], "functionDeclaration": "function(){return 1}"}); err == nil || !strings.Contains(err.Error(), "Could not find object") {
		t.Fatalf("released: %v", err)
	}
	if r := z3RealCDP(t, a, b, "Runtime.callFunctionOn", map[string]any{"executionContextId": 1, "functionDeclaration": "async () => { await 0; throw new Error('x1') }", "awaitPromise": true}); r["exceptionDetails"] == nil {
		t.Fatalf("callFunctionOn throw: %v", r)
	}
	z3RealCDP(t, a, b, "Runtime.addBinding", map[string]any{"name": "z3bind"})
	if z3RealJS(t, b, "typeof window.z3bind") != "function" {
		t.Fatal("addBinding")
	}
	if v := z3RealCDP(t, a, b, "Browser.getVersion", nil); v["product"] != "WebKit" || v["userAgent"] == "" {
		t.Fatalf("getVersion: %v", v)
	}
	if v := z3RealCDP(t, a, b, "Page.getFrameTree", nil); !strings.Contains(fmt.Sprint(v), "127.0.0.1") {
		t.Fatalf("getFrameTree: %v", v)
	}
}

func TestZ3RealDOM(t *testing.T) {
	a, b, _ := z3RealSetup(t)
	cdp := func(m string, p map[string]any) map[string]any { return z3RealCDP(t, a, b, m, p) }
	doc := cdp("DOM.getDocument", map[string]any{"depth": -1})["root"].(map[string]any)
	if doc["nodeName"] != "#document" || doc["nodeType"] != 9.0 || !strings.Contains(fmt.Sprint(doc), "localName:button") {
		t.Fatalf("getDocument: %v", doc["nodeName"])
	}
	root := doc["nodeId"]
	box := cdp("DOM.querySelector", map[string]any{"nodeId": root, "selector": "#box"})["nodeId"]
	if box == 0.0 || box == nil {
		t.Fatal("querySelector #box")
	}
	if n := cdp("DOM.querySelector", map[string]any{"nodeId": root, "selector": "#nope"})["nodeId"]; n != 0.0 {
		t.Fatalf("querySelector none: %v", n)
	}
	if ids := cdp("DOM.querySelectorAll", map[string]any{"nodeId": root, "selector": "input"})["nodeIds"].([]any); len(ids) != 2 {
		t.Fatalf("querySelectorAll: %v", ids)
	}
	if n := cdp("DOM.describeNode", map[string]any{"backendNodeId": box})["node"].(map[string]any); n["localName"] != "div" || fmt.Sprint(n["attributes"]) != "[id box class a b]" {
		t.Fatalf("describeNode: %v", n)
	}
	if ids := cdp("DOM.pushNodesByBackendIdsToFrontend", map[string]any{"backendNodeIds": []any{box}})["nodeIds"].([]any); ids[0] != box {
		t.Fatalf("push: %v", ids)
	}
	obj := cdp("DOM.resolveNode", map[string]any{"nodeId": box})["object"].(map[string]any)
	if obj["description"] != "div#box.a.b" {
		t.Fatalf("resolveNode: %v", obj)
	}
	if n := cdp("DOM.requestNode", map[string]any{"objectId": obj["objectId"]})["nodeId"]; n != box {
		t.Fatalf("requestNode: %v", n)
	}
	if r := cdp("Runtime.callFunctionOn", map[string]any{"objectId": obj["objectId"], "functionDeclaration": "function(){return this.id}", "returnByValue": true}); r["result"].(map[string]any)["value"] != "box" {
		t.Fatalf("callFunctionOn node: %v", r)
	}
	cdp("DOM.setAttributeValue", map[string]any{"nodeId": box, "name": "data-x", "value": "1"})
	if h := cdp("DOM.getOuterHTML", map[string]any{"nodeId": box})["outerHTML"]; !strings.Contains(h.(string), `data-x="1"`) {
		t.Fatalf("getOuterHTML: %v", h)
	}
	cdp("DOM.removeAttribute", map[string]any{"nodeId": box, "name": "data-x"})
	if at := cdp("DOM.getAttributes", map[string]any{"nodeId": box})["attributes"]; fmt.Sprint(at) != "[id box class a b]" {
		t.Fatalf("getAttributes: %v", at)
	}
	m := cdp("DOM.getBoxModel", map[string]any{"nodeId": box})["model"].(map[string]any)
	// 300,300 + margin 3: border box 214 wide (200 + 2*5 + 2*2).
	if m["width"] != 214.0 || fmt.Sprint(m["border"].([]any)[:2]) != "[303 303]" || fmt.Sprint(m["content"].([]any)[:2]) != "[310 310]" || fmt.Sprint(m["margin"].([]any)[:2]) != "[300 300]" {
		t.Fatalf("getBoxModel: %v", m)
	}
	if q := cdp("DOM.getContentQuads", map[string]any{"nodeId": box})["quads"].([]any); len(q) != 1 {
		t.Fatalf("getContentQuads: %v", q)
	}
	if n := cdp("DOM.getNodeForLocation", map[string]any{"x": 400, "y": 400})["backendNodeId"]; n != box {
		t.Fatalf("getNodeForLocation: %v want %v", n, box)
	}
	in := cdp("DOM.querySelector", map[string]any{"nodeId": root, "selector": "#in"})["nodeId"]
	cdp("DOM.focus", map[string]any{"nodeId": in})
	if z3RealJS(t, b, "document.activeElement.id") != "in" {
		t.Fatal("focus")
	}
	cdp("DOM.scrollIntoViewIfNeeded", map[string]any{"nodeId": box})
	gone := cdp("DOM.querySelector", map[string]any{"nodeId": root, "selector": "#gone"})["nodeId"]
	cdp("DOM.removeNode", map[string]any{"nodeId": gone})
	if z3RealJS(t, b, "!!document.getElementById('gone')") != false {
		t.Fatal("removeNode")
	}
	cs := cdp("CSS.getComputedStyleForNode", map[string]any{"nodeId": box})
	if !strings.Contains(fmt.Sprint(cs), "background-color value:rgb(200, 220, 230)") {
		t.Fatalf("computed: %.300v", cs)
	}
	ms := cdp("CSS.getMatchedStylesForNode", map[string]any{"nodeId": box})
	if !strings.Contains(fmt.Sprint(ms), "text:#box") {
		t.Fatalf("matched: %.400v", ms)
	}
	cdp("Overlay.highlightNode", map[string]any{"nodeId": box, "highlightConfig": map[string]any{"contentColor": map[string]any{"r": 1, "g": 2, "b": 3, "a": 0.5}}})
	if v := z3RealJS(t, b, "(()=>{const e=window[Symbol.for('alma.cdp.highlight')];return e&&e.isConnected?e.style.left+' '+e.style.width:''})()"); v != "303px 214px" {
		t.Fatalf("highlight: %v", v)
	}
	cdp("Overlay.hideHighlight", nil)
	if v := z3RealJS(t, b, "!!window[Symbol.for('alma.cdp.highlight')]"); v != false {
		t.Fatal("hideHighlight")
	}
	ax := fmt.Sprint(cdp("Accessibility.getFullAXTree", nil)["nodes"])
	for _, want := range []string{"value:RootWebArea", "value:textbox", "value:button", "value:Go now", "value:heading", "value:Head"} {
		if !strings.Contains(ax, want) {
			t.Fatalf("AX tree lacks %s: %.600s", want, ax)
		}
	}
	// Files on a file input.
	dir := t.TempDir()
	f := filepath.Join(dir, "up.txt")
	_ = os.WriteFile(f, []byte("hello"), 0o644)
	fin := cdp("DOM.querySelector", map[string]any{"nodeId": root, "selector": "#f"})["nodeId"]
	cdp("DOM.setFileInputFiles", map[string]any{"nodeId": fin, "files": []any{f}})
	if v := z3RealJS(t, b, "(()=>{const i=document.getElementById('f');return i.files.length+':'+i.files[0].name+':'+i.hasAttribute('data-z3-up')})()"); v != "1:up.txt:false" {
		t.Fatalf("setFileInputFiles: %v", v)
	}
	if _, err := z3RealTry(a, b, "DOM.setFileInputFiles", map[string]any{"nodeId": box, "files": []any{f}}); err == nil || !strings.Contains(err.Error(), "not a file input") {
		t.Fatalf("setFileInputFiles on a div: %v", err)
	}
}

func TestZ3RealScriptsAndEmulation(t *testing.T) {
	a, b, _ := z3RealSetup(t)
	cdp := func(m string, p map[string]any) map[string]any { return z3RealCDP(t, a, b, m, p) }
	id := cdp("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": "window.__z3x=(window.__z3x||0)+1"})["identifier"]
	cdp("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": "window.__z3y=window.__z3x*10"})
	z3EmuViewport(b, map[string]any{"mobile": true}, 390, 844)
	z3RealLoad(t, b, "")
	if v := z3RealJS(t, b, "[window.__z3x,window.__z3y,devicePixelRatio,screen.width,navigator.maxTouchPoints,'ontouchstart' in window,matchMedia('(pointer: coarse)').matches,matchMedia('(hover: hover)').matches,getComputedStyle(document.getElementById('box')).textDecorationColor].join()"); v != "1,10,3,390,5,true,true,false,rgb(7, 8, 9)" {
		t.Fatalf("after reload: %v", v)
	}
	// Touch events from Input.dispatchTouchEvent.
	z3RealJS(t, b, "window.__t=[]")
	cdp("Input.dispatchTouchEvent", map[string]any{"type": "touchStart", "touchPoints": []any{map[string]any{"x": 400, "y": 400}}})
	cdp("Input.dispatchTouchEvent", map[string]any{"type": "touchEnd", "touchPoints": []any{}})
	time.Sleep(300 * time.Millisecond)
	if v := fmt.Sprint(z3RealJS(t, b, "__t.join(' ')")); !strings.Contains(v, "touchstart:box:") || !strings.Contains(v, "touchend:box:") || !strings.Contains(v, "click:box:true") {
		t.Fatalf("touch: %v", v)
	}
	cdp("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": id})
	if _, err := z3RealTry(a, b, "Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": id}); err == nil {
		t.Fatal("removed twice")
	}
	z3EmuClearViewport(b)
	if v := z3RealJS(t, b, "[devicePixelRatio===3,navigator.maxTouchPoints===5,matchMedia('(pointer: coarse)').matches].join()"); v != "false,false,false" {
		t.Fatalf("cleared at once: %v", v)
	}
	z3RealLoad(t, b, "")
	if v := z3RealJS(t, b, "[String(window.__z3x),String(window.__z3y),navigator.maxTouchPoints===5].join()"); v != "undefined,NaN,false" {
		t.Fatalf("after remove: %v", v)
	}
	// Emulated media: dark scheme and print.
	cdp("Emulation.setEmulatedMedia", map[string]any{"media": "print", "features": []any{map[string]any{"name": "prefers-color-scheme", "value": "dark"}}})
	if v := z3RealJS(t, b, "(()=>{const s=getComputedStyle(document.getElementById('box'));return [s.color,s.outlineColor,matchMedia('print').matches,matchMedia('screen').matches,matchMedia('(prefers-color-scheme: dark)').matches,matchMedia('(prefers-color-scheme: light)').matches].join(' ')})()"); v != "rgb(1, 2, 3) rgb(4, 5, 6) true false true false" {
		t.Fatalf("media: %v", v)
	}
	z3RealLoad(t, b, "")
	if v := z3RealJS(t, b, "getComputedStyle(document.getElementById('box')).color+' '+matchMedia('print').matches"); v != "rgb(1, 2, 3) true" {
		t.Fatalf("media after reload: %v", v)
	}
	cdp("Emulation.setEmulatedMedia", map[string]any{"media": "", "features": []any{}})
	if v := z3RealJS(t, b, "getComputedStyle(document.getElementById('box')).color+' '+matchMedia('print').matches"); v == "rgb(1, 2, 3) true" {
		t.Fatalf("media reset: %v", v)
	}
	z3RealLoad(t, b, "")
}

func TestZ3RealCookies(t *testing.T) {
	a, b, u := z3RealSetup(t)
	cdp := func(m string, p map[string]any) map[string]any { return z3RealCDP(t, a, b, m, p) }
	if r := cdp("Network.setCookie", map[string]any{"name": "z3c", "value": "v1", "url": u}); r["success"] != true {
		t.Fatalf("setCookie: %v", r)
	}
	cdp("Network.setCookies", map[string]any{"cookies": []any{map[string]any{"name": "z3d", "value": "v2", "url": u, "httpOnly": true}}})
	if v := fmt.Sprint(z3RealJS(t, b, "document.cookie")); !strings.Contains(v, "z3c=v1") || strings.Contains(v, "z3d") {
		t.Fatalf("document.cookie: %v", v)
	}
	cs, err := b.sess.Cookies.List(mygo.CookieFilter{URL: u})
	if err != nil || len(cs) != 2 {
		t.Fatalf("list: %v %v", cs, err)
	}
	cdp("Network.deleteCookies", map[string]any{"name": "z3c", "url": u})
	if v := fmt.Sprint(z3RealJS(t, b, "document.cookie")); strings.Contains(v, "z3c") {
		t.Fatalf("deleteCookies: %v", v)
	}
	cdp("Network.clearBrowserCookies", nil)
	if cs, _ := b.sess.Cookies.List(mygo.CookieFilter{URL: u}); len(cs) != 0 {
		t.Fatalf("clear: %v", cs)
	}
}
