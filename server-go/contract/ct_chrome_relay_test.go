//go:build contract

package contract

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A scripted peer plays the Chrome extension on /ws/browser-relay, so every
// browser operation is exercised end to end without a browser. launch-chrome
// is only called where no loadable Chromium exists (it would start one).

const crBadTab = 13 // the fake extension fails every request for this tab

var crPNG = []byte("\x89PNG\r\n\x1a\nct-relay-shot")

// fakeExtension answers the relay's requests like the extension would.
func fakeExtension(p *ctPeer, m map[string]any) {
	id, _ := m["id"].(string)
	method, _ := m["method"].(string)
	if id == "" || method == "" {
		return
	}
	params, _ := m["params"].(map[string]any)
	tab, _ := params["tabId"].(float64)
	reply := func(result any) { _ = p.send(map[string]any{"id": id, "result": result}) }
	fail := func(msg string) { _ = p.send(map[string]any{"id": id, "error": map[string]any{"message": msg}}) }
	if tab == crBadTab {
		fail("ct cdp failure")
		return
	}
	switch method {
	case "tabs.list":
		reply([]any{
			map[string]any{"id": 1, "url": "https://ct.example/one", "title": "One", "active": true},
			map[string]any{"id": crBadTab, "url": "https://ct.example/bad", "title": "Bad", "active": false},
			map[string]any{"id": 7, "url": "https://ct.example/new", "title": "Created", "active": false},
		})
	case "tabs.create":
		// Answers before the navigation commits; the settled values come from tabs.list.
		reply(map[string]any{"id": 7, "url": "", "title": "", "active": true})
	case "tabs.navigate":
		reply(map[string]any{"url": params["url"], "title": "Navigated"})
	case "tabs.screenshot":
		if _, ok := params["tabId"]; ok && tab == 99 {
			reply(map[string]any{"success": false, "error": "ct no such tab"})
			return
		}
		reply(map[string]any{"success": true, "image_base64": base64.StdEncoding.EncodeToString(crPNG), "width": 800, "height": 600, "url": "https://ct.example/one", "title": "One"})
	case "debugger.detach":
		reply(map[string]any{"detached": true})
	case "cdp.send":
		cdp, _ := params["method"].(string)
		cp, _ := params["params"].(map[string]any)
		switch cdp {
		case "Runtime.evaluate":
			expr, _ := cp["expression"].(string)
			switch {
			case strings.HasPrefix(expr, "ct-eval"):
				reply(map[string]any{"result": map[string]any{"type": "string", "value": "ct-value"}})
			case strings.HasPrefix(expr, "ct-undefined"):
				reply(map[string]any{"result": map[string]any{"type": "undefined"}})
			case strings.HasPrefix(expr, "ct-throw"):
				reply(map[string]any{"result": map[string]any{"type": "object"}, "exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "Error: ct boom"}}})
			default:
				// Element probes find nothing; scroll/history calls need no value.
				reply(map[string]any{"result": map[string]any{"type": "object", "subtype": "null", "value": nil}})
			}
		case "DOM.getDocument":
			reply(map[string]any{"root": map[string]any{"nodeId": 1}})
		case "DOM.querySelector":
			reply(map[string]any{"nodeId": 5})
		case "DOM.setFileInputFiles":
			reply(map[string]any{})
		default:
			fail("ct: unsupported " + cdp)
		}
	default:
		fail("ct: unsupported " + method)
	}
}

func crToken(c *ctClient) string {
	return str(c.get("/api/chrome-relay/token").Want(200).Obj()["token"])
}

func crConnected(c *ctClient) bool {
	return c.get("/api/chrome-relay/status").Want(200).Obj()["connected"] == true
}

// crConnect connects the fake extension and waits until the server sees it.
func crConnect(t *testing.T, c *ctClient) *ctPeer {
	t.Helper()
	p := peerDial(t, "/ws/browser-relay?token="+crToken(c), fakeExtension)
	eventually(t, 5*time.Second, "relay connected", func() bool { return crConnected(c) })
	t.Cleanup(func() {
		p.close()
		eventually(t, 5*time.Second, "relay disconnected", func() bool { return !crConnected(c) })
	})
	return p
}

func crSkipIfRealExtension(t *testing.T, c *ctClient) {
	t.Helper()
	if crConnected(c) {
		t.Skip("a Chrome extension is connected to this server")
	}
}

// crCDP returns the CDP calls the fake extension received (method names).
func crCDP(p *ctPeer, mark int) []string {
	var out []string
	for _, m := range p.received(nil)[mark:] {
		if m["method"] == "cdp.send" {
			out = append(out, str(dig(m, "params", "method")))
		}
	}
	return out
}

func TestChromeRelayTokenAndStatus(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)

	// route: GET /api/chrome-relay/status
	st := c.get("/api/chrome-relay/status").Want(200).Obj()
	assertShape(t, "status", st, obj{"connected": false, "attachedTabs": arr{}, "extensionPath": "string|null", "extensionError?": "string"})

	// route: GET /api/chrome-relay/extension-path
	ep := c.get("/api/chrome-relay/extension-path").Want(200).Obj()
	assertShape(t, "extension-path", ep, obj{"path": "string|null", "available": "bool", "error?": "string"})
	if (ep["path"] != nil) != (ep["available"] == true) || ep["path"] != st["extensionPath"] {
		t.Errorf("extension-path %v vs status %v", ep, st)
	}
	if p := str(ep["path"]); p != "" {
		if _, err := os.Stat(filepath.Join(p, "manifest.json")); err != nil {
			t.Errorf("extension at %s has no manifest: %v", p, err)
		}
	}

	// route: GET /api/chrome-relay/token
	tok := crToken(c)
	if len(tok) != 64 || crToken(c) != tok {
		t.Errorf("token %q, want a stable 64-hex token", tok)
	}
	// route: POST /api/chrome-relay/token/regenerate
	nt := str(c.post("/api/chrome-relay/token/regenerate", map[string]any{}).Want(200).Obj()["token"])
	if len(nt) != 64 || nt == tok || crToken(c) != nt {
		t.Errorf("regenerated token %q (old %q, now %q)", nt, tok, crToken(c))
	}
	// Persisted in settings.
	if s := c.get("/api/settings").Want(200).Obj(); s["chromeRelayAuthToken"] != nil && s["chromeRelayAuthToken"] != nt {
		t.Errorf("settings chromeRelayAuthToken = %v, want %s", s["chromeRelayAuthToken"], nt)
	}

	// route: GET /api/browser-relay/config
	cfg := c.get("/api/browser-relay/config").Want(200).Obj()
	assertShape(t, "relay config", cfg, obj{"port": "number", "token": nt})
	c.hdr.Set("Origin", "chrome-extension://ctextensionid")
	c.get("/api/browser-relay/config").Want(200)
	c.hdr.Set("Origin", "https://evil.example")
	assertShape(t, "relay config web origin", c.get("/api/browser-relay/config").Want(403).Obj(), obj{"error": originRefused})
	c.hdr.Del("Origin")

	// route: WS /ws/browser-relay
	// The old token (and none) is refused with 4001.
	for _, q := range []string{"?token=" + tok, "", "?token="} {
		p := peerDial(t, "/ws/browser-relay"+q, nil)
		code, ok := p.waitClosed(5 * time.Second)
		if !ok || code != 4001 {
			t.Errorf("relay with token %q closed=%v code=%v, want 4001", q, ok, code)
		}
	}
	if crConnected(c) {
		t.Errorf("connected after refused tokens")
	}
}

func TestChromeRelayLaunchChrome(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		filepath.Join(home, "Applications", "Chromium.app", "Contents", "MacOS", "Chromium"),
		"/Applications/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
		filepath.Join(home, "Applications", "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"),
		"/usr/bin/chromium", "/usr/bin/chromium-browser", "/snap/bin/chromium",
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Chromium", "Application", "chrome.exe"),
	} {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("%s exists: launch-chrome would start it", p)
		}
	}
	c := newClient(t)
	// route: POST /api/chrome-relay/launch-chrome
	r := c.post("/api/chrome-relay/launch-chrome", map[string]any{}).Want(500).Obj()
	switch r["code"] {
	case "CHROME_NOT_FOUND":
		if r["error"] != "Could not find Chrome installation" {
			t.Errorf("not found error = %v", r)
		}
	case "LOAD_EXTENSION_UNSUPPORTED":
		if !strings.Contains(str(r["error"]), "Load unpacked") {
			t.Errorf("branded Chrome error = %v", r)
		}
	default:
		t.Errorf("launch-chrome = %v", r)
	}
}

func TestChromeRelayNotConnected(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	const nc = "Chrome extension is not connected"

	type call struct {
		path string
		body map[string]any
		code int
		want obj
	}
	calls := []call{
		// route: POST /api/chrome-relay/tabs
		{"/api/chrome-relay/tabs", nil, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/tabs/create
		{"/api/chrome-relay/tabs/create", map[string]any{"url": "https://ct.example"}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/navigate
		{"/api/chrome-relay/navigate", map[string]any{"tabId": 1, "url": "https://ct.example"}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/screenshot
		{"/api/chrome-relay/screenshot", nil, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/read
		{"/api/chrome-relay/read", map[string]any{"tabId": 1}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/read-dom
		{"/api/chrome-relay/read-dom", map[string]any{"tabId": 1}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/scroll
		{"/api/chrome-relay/scroll", map[string]any{"tabId": 1, "direction": "down"}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/back
		{"/api/chrome-relay/back", map[string]any{"tabId": 1}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/forward
		{"/api/chrome-relay/forward", map[string]any{"tabId": 1}, 500, obj{"error": nc}},
		// route: POST /api/chrome-relay/detach-all
		{"/api/chrome-relay/detach-all", nil, 500, obj{"error": nc}},
		// These catch the failure and answer 200 with it.
		// route: POST /api/chrome-relay/click
		{"/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "#go"}, 200, obj{"success": false, "selector": "#go", "error": nc}},
		// route: POST /api/chrome-relay/type
		{"/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#q", "text": "hi"}, 200, obj{"success": false, "reason": "exception", "error": nc}},
		// route: POST /api/chrome-relay/eval
		{"/api/chrome-relay/eval", map[string]any{"tabId": 1, "code": "1"}, 200, obj{"result": "", "error": nc}},
		// route: POST /api/chrome-relay/upload
		{"/api/chrome-relay/upload", map[string]any{"tabId": 1, "filePath": "/tmp/x"}, 200, obj{"success": false, "error": nc}},
		// NODE-BUG: detach answers 200 {error} on failure (every other
		// failing op answers 500 or a success:false body).
		// route: POST /api/chrome-relay/detach
		{"/api/chrome-relay/detach", map[string]any{"tabId": 1}, 200, obj{"error": nc}},
	}
	for _, cl := range calls {
		var body any = cl.body
		if cl.body == nil {
			body = map[string]any{}
		}
		r := c.post(cl.path, body).Want(cl.code)
		assertShape(t, cl.path, r.Obj(), cl.want)
	}
}

func TestChromeRelayOperations(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	p := crConnect(t, c)

	// route: WS /ws/browser-relay
	// Status pushes update attachedTabs; pings are answered.
	if err := p.send(map[string]any{"type": "status", "attachedTabs": []any{1, 7}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "attachedTabs from status", func() bool {
		a, _ := c.get("/api/chrome-relay/status").Want(200).Obj()["attachedTabs"].([]any)
		return len(a) == 2 && a[0] == 1.0 && a[1] == 7.0
	})
	_ = p.send(map[string]any{"type": "ping"})
	p.waitMsg(5*time.Second, "pong", func(m map[string]any) bool { return m["type"] == "pong" })
	// Malformed and unknown messages are ignored.
	_ = p.conn.Write(t.Context(), websocket.MessageText, []byte("not json"))
	_ = p.send(map[string]any{"id": "req_unknown", "result": 1})
	if !crConnected(c) {
		t.Fatalf("disconnected by junk messages")
	}

	// route: POST /api/chrome-relay/tabs
	tabs := c.post("/api/chrome-relay/tabs", map[string]any{}).Want(200).Obj()
	assertShape(t, "tabs", tabs, obj{"tabs": arr{obj{"id": "number", "url": "string", "title": "string"}}})
	if n := len(tabs["tabs"].([]any)); n != 3 {
		t.Errorf("tabs = %d, want 3", n)
	}
	req := p.waitMsg(time.Second, "tabs.list request", func(m map[string]any) bool { return m["method"] == "tabs.list" })
	if id := str(req["id"]); !strings.HasPrefix(id, "req_") {
		t.Errorf("request id %q", id)
	}
	assertShape(t, "tabs.list request", req, obj{"params": obj{}})

	// route: POST /api/chrome-relay/tabs/create
	// The created tab's url/title are settled from tabs.list.
	ct := c.post("/api/chrome-relay/tabs/create", map[string]any{"url": "https://ct.example/new"}).Want(200).Obj()
	assertShape(t, "tabs/create", ct, obj{"id": 7.0, "url": "https://ct.example/new", "title": "Created", "active": true})
	if r := p.waitMsg(time.Second, "tabs.create", func(m map[string]any) bool { return m["method"] == "tabs.create" }); dig(r, "params", "url") != "https://ct.example/new" {
		t.Errorf("tabs.create params = %v", r["params"])
	}

	// route: POST /api/chrome-relay/navigate
	nv := c.post("/api/chrome-relay/navigate", map[string]any{"tabId": 1, "url": "https://ct.example/two"}).Want(200).Obj()
	assertShape(t, "navigate", nv, obj{"url": "https://ct.example/two", "title": "Navigated"})
	r := c.post("/api/chrome-relay/navigate", map[string]any{"tabId": crBadTab, "url": "https://x"}).Want(500).Obj()
	if r["error"] != "ct cdp failure" {
		t.Errorf("navigate failure = %v", r)
	}

	// route: POST /api/chrome-relay/screenshot
	sh := c.post("/api/chrome-relay/screenshot", map[string]any{"tabId": 1}).Want(200).Obj()
	assertShape(t, "screenshot", sh, obj{"path": "string", "url": "https://ct.example/one", "title": "One", "width": 800.0, "height": 600.0})
	sp := str(sh["path"])
	t.Cleanup(func() { os.Remove(sp) })
	if b, err := os.ReadFile(sp); err != nil || string(b) != string(crPNG) {
		t.Errorf("screenshot file %s = %q, %v", sp, b, err)
	}
	if !strings.HasPrefix(filepath.Base(sp), "alma-screenshot-") || !strings.HasSuffix(sp, ".png") {
		t.Errorf("screenshot path %s", sp)
	}
	r = c.post("/api/chrome-relay/screenshot", map[string]any{"tabId": 99}).Want(500).Obj()
	if r["error"] != "ct no such tab" {
		t.Errorf("screenshot failure = %v", r)
	}

	// route: POST /api/chrome-relay/eval
	ev := c.post("/api/chrome-relay/eval", map[string]any{"tabId": 1, "code": "ct-eval 1+1"}).Want(200).Obj()
	assertShape(t, "eval", ev, obj{"result": "ct-value", "type": "string"})
	evReq := p.waitMsg(time.Second, "eval cdp", func(m map[string]any) bool {
		return dig(m, "params", "method") == "Runtime.evaluate" && dig(m, "params", "params", "expression") == "ct-eval 1+1"
	})
	assertShape(t, "eval cdp params", dig(evReq, "params"), obj{"tabId": 1.0, "params": obj{"replMode": true, "awaitPromise": true, "userGesture": true}})
	ev = c.post("/api/chrome-relay/eval", map[string]any{"tabId": 1, "code": "ct-undefined"}).Want(200).Obj()
	if ev["result"] != "" || ev["type"] != "undefined" || !strings.Contains(str(ev["error"]), "evaluated to undefined") {
		t.Errorf("eval undefined = %v", ev)
	}
	ev = c.post("/api/chrome-relay/eval", map[string]any{"tabId": 1, "code": "ct-throw"}).Want(200).Obj()
	assertShape(t, "eval throw", ev, obj{"result": "", "error": "Error: ct boom"})

	// route: POST /api/chrome-relay/click
	cl := c.post("/api/chrome-relay/click", map[string]any{"tabId": crBadTab, "selector": "#go"}).Want(200).Obj()
	assertShape(t, "click failure", cl, obj{"success": false, "selector": "#go", "error": "ct cdp failure"})
	cl = c.post("/api/chrome-relay/click", map[string]any{"tabId": 1, "selector": "#missing"}).Want(200).Obj()
	assertShape(t, "click no match", cl, obj{"success": false, "error": "string"})

	// route: POST /api/chrome-relay/type
	ty := c.post("/api/chrome-relay/type", map[string]any{"tabId": 1, "selector": "#q", "text": "hi"}).Want(200).Obj()
	assertShape(t, "type not found", ty, obj{"success": false, "reason": "not_found", "error": "string"})
	ty = c.post("/api/chrome-relay/type", map[string]any{"tabId": crBadTab, "selector": "#q", "text": "hi"}).Want(200).Obj()
	assertShape(t, "type failure", ty, obj{"success": false, "reason": "exception", "error": "ct cdp failure"})

	// route: POST /api/chrome-relay/read
	assertShape(t, "read failure", c.post("/api/chrome-relay/read", map[string]any{"tabId": crBadTab}).Want(500).Obj(), obj{"error": "ct cdp failure"})
	// route: POST /api/chrome-relay/read-dom
	assertShape(t, "read-dom failure", c.post("/api/chrome-relay/read-dom", map[string]any{"tabId": crBadTab}).Want(500).Obj(), obj{"error": "ct cdp failure"})

	// route: POST /api/chrome-relay/scroll
	mk := len(p.received(nil))
	assertShape(t, "scroll", c.post("/api/chrome-relay/scroll", map[string]any{"tabId": 1, "direction": "up", "amount": 120}).Want(200).Obj(), obj{"success": true})
	assertShape(t, "scroll default", c.post("/api/chrome-relay/scroll", map[string]any{"tabId": 1, "direction": "down"}).Want(200).Obj(), obj{"success": true})
	var exprs []string
	for _, m := range p.received(nil)[mk:] {
		exprs = append(exprs, str(dig(m, "params", "params", "expression")))
	}
	if strings.Join(exprs, "|") != "window.scrollBy(0, -120)|window.scrollBy(0, 500)" {
		t.Errorf("scroll expressions = %v", exprs)
	}
	c.post("/api/chrome-relay/scroll", map[string]any{"tabId": crBadTab, "direction": "down"}).Want(500)

	// route: POST /api/chrome-relay/back
	mk = len(p.received(nil))
	assertShape(t, "back", c.post("/api/chrome-relay/back", map[string]any{"tabId": 1}).Want(200).Obj(), obj{"success": true})
	// route: POST /api/chrome-relay/forward
	assertShape(t, "forward", c.post("/api/chrome-relay/forward", map[string]any{"tabId": 1}).Want(200).Obj(), obj{"success": true})
	exprs = nil
	for _, m := range p.received(nil)[mk:] {
		exprs = append(exprs, str(dig(m, "params", "params", "expression")))
	}
	if strings.Join(exprs, "|") != "history.back()|history.forward()" {
		t.Errorf("history expressions = %v", exprs)
	}
	c.post("/api/chrome-relay/back", map[string]any{"tabId": crBadTab}).Want(500)
	c.post("/api/chrome-relay/forward", map[string]any{"tabId": crBadTab}).Want(500)

	// route: POST /api/chrome-relay/upload
	mk = len(p.received(nil))
	up := c.post("/api/chrome-relay/upload", map[string]any{"tabId": 1, "filePath": "/tmp/ct-upload.txt"}).Want(200).Obj()
	assertShape(t, "upload", up, obj{"success": true})
	if got := strings.Join(crCDP(p, mk), ","); got != "DOM.getDocument,DOM.querySelector,DOM.setFileInputFiles" {
		t.Errorf("upload CDP calls = %s", got)
	}
	ms := p.received(nil)[mk:]
	if sel := dig(ms[1], "params", "params", "selector"); sel != `input[type="file"]` {
		t.Errorf("default upload selector = %v", sel)
	}
	if f := dig(ms[2], "params", "params", "files"); f == nil || dig(f, 0) != "/tmp/ct-upload.txt" {
		t.Errorf("setFileInputFiles files = %v", f)
	}
	up = c.post("/api/chrome-relay/upload", map[string]any{"tabId": crBadTab, "selector": "#f", "filePath": "/x"}).Want(200).Obj()
	assertShape(t, "upload failure", up, obj{"success": false, "error": "ct cdp failure"})

	// route: POST /api/chrome-relay/detach
	assertShape(t, "detach", c.post("/api/chrome-relay/detach", map[string]any{"tabId": 1}).Want(200).Obj(), obj{"detached": true})
	assertShape(t, "detach failure", c.post("/api/chrome-relay/detach", map[string]any{"tabId": crBadTab}).Want(200).Obj(), obj{"error": "ct cdp failure"})

	// route: POST /api/chrome-relay/detach-all
	da := c.post("/api/chrome-relay/detach-all", map[string]any{}).Want(200).Obj()
	assertShape(t, "detach-all", da, obj{"results": arr{obj{"tabId": "number", "detached": "bool"}}})
	got := map[float64]any{}
	for _, x := range da["results"].([]any) {
		got[dig(x, "tabId").(float64)] = dig(x, "detached")
	}
	if got[1] != true || got[7] != true || got[crBadTab] != false || len(got) != 3 {
		t.Errorf("detach-all results = %v", got)
	}
}

// A request in flight when the extension goes away fails at once, and the
// status follows the connection.
func TestChromeRelayDisconnect(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	// An extension that never answers.
	p := peerDial(t, "/ws/browser-relay?token="+crToken(c), nil)
	eventually(t, 5*time.Second, "relay connected", func() bool { return crConnected(c) })
	_ = p.send(map[string]any{"type": "status", "attachedTabs": []any{3}})

	done := make(chan *ctResp, 1)
	c2 := newClient(t)
	go func() { done <- c2.do("POST", "/api/chrome-relay/tabs", map[string]any{}) }()
	p.waitMsg(5*time.Second, "pending tabs.list", func(m map[string]any) bool { return m["method"] == "tabs.list" })
	p.close()
	select {
	case r := <-done:
		if r.Status != 500 || !strings.Contains(string(r.Body), "Chrome extension disconnected") {
			t.Errorf("pending request after disconnect = %d %s", r.Status, r.Body)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("pending request not rejected on disconnect")
	}
	st := c.get("/api/chrome-relay/status").Want(200).Obj()
	if st["connected"] != false || len(st["attachedTabs"].([]any)) != 0 {
		t.Errorf("status after disconnect = %v", st)
	}
}

// A second extension connection replaces the first, which is closed.
func TestChromeRelayReplaceConnection(t *testing.T) {
	c := newClient(t)
	crSkipIfRealExtension(t, c)
	first := peerDial(t, "/ws/browser-relay?token="+crToken(c), fakeExtension)
	eventually(t, 5*time.Second, "first connected", func() bool { return crConnected(c) })
	second := peerDial(t, "/ws/browser-relay?token="+crToken(c), fakeExtension)
	t.Cleanup(func() {
		second.close()
		eventually(t, 5*time.Second, "relay disconnected", func() bool { return !crConnected(c) })
	})
	if _, ok := first.waitClosed(5 * time.Second); !ok {
		t.Fatalf("first connection not closed when the second connected")
	}
	time.Sleep(200 * time.Millisecond)
	// The replaced socket's late close must not clear the new connection.
	r := c.post("/api/chrome-relay/tabs", map[string]any{})
	if !crConnected(c) || r.Status != 200 {
		t.Errorf("replacing connection lost: tabs %d %s", r.Status, r.Body)
	}
}
