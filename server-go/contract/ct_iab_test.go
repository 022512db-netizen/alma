//go:build contract

package contract

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// The in-app browser has no page in the headless server: every op is
// exercised in its "nothing bound" state, and the forwarding to the native
// app's host (/ws/iab-host) is exercised with a scripted fake host. No
// window, page or real browser is ever opened.

// iabNoHost fails the test when a native host is still registered (a
// previous test's fake host must be gone before the no-target contract
// holds).
func iabNoHost(t *testing.T, c *ctClient) {
	t.Helper()
	eventually(t, 5*time.Second, "no iab host connected", func() bool {
		return c.get("/api/iab/host").Want(200).Obj()["connected"] == false
	})
}

// iabFakeHost is the native app's in-app browser host: it records every
// request and answers with reply (nil = do not answer).
type iabFakeHost struct {
	p     *ctPeer
	mu    sync.Mutex
	reply func(op string, body map[string]any) (status any, respBody any, ok bool)
}

// iabHost registers a fake host announcing targets, of which want are valid.
func iabHost(t *testing.T, c *ctClient, targets []any, want int) *iabFakeHost {
	t.Helper()
	h := &iabFakeHost{}
	h.reply = func(op string, body map[string]any) (any, any, bool) {
		return 200, map[string]any{"ct": "host", "op": op, "body": body}, true
	}
	h.p = peerDial(t, "/ws/iab-host", func(p *ctPeer, m map[string]any) {
		if m["type"] != "request" {
			return
		}
		h.mu.Lock()
		reply := h.reply
		h.mu.Unlock()
		body, _ := m["body"].(map[string]any)
		st, rb, ok := reply(str(m["op"]), body)
		if !ok {
			return
		}
		resp := map[string]any{"type": "response", "id": m["id"], "status": st}
		if rb != nil {
			resp["body"] = rb
		}
		p.send(resp)
	})
	t.Cleanup(func() {
		h.p.close()
		iabNoHost(t, c)
	})
	if targets != nil {
		h.p.send(map[string]any{"type": "hello", "targets": targets})
	}
	eventually(t, 5*time.Second, "iab host registered", func() bool {
		o := c.get("/api/iab/host").Want(200).Obj()
		ts, _ := o["targets"].([]any)
		return o["connected"] == true && len(ts) == want
	})
	return h
}

func (h *iabFakeHost) setReply(f func(op string, body map[string]any) (any, any, bool)) {
	h.mu.Lock()
	h.reply = f
	h.mu.Unlock()
}

// requests returns the requests the host has received for op.
func (h *iabFakeHost) requests(op string) []map[string]any {
	return h.p.received(func(m map[string]any) bool { return m["type"] == "request" && m["op"] == op })
}

// iabWorkspaceThread creates a workspace (on a temp dir) and a thread in it.
func iabWorkspaceThread(t *testing.T, c *ctClient) (wsID, threadID string) {
	t.Helper()
	dir := t.TempDir()
	w := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct iab")}).Want(200, 201).Obj()
	wsID = str(w["id"])
	if wsID == "" {
		t.Fatalf("workspace without id: %v", w)
	}
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(wsID)) })
	th := ctThread(t, c, map[string]any{"workspaceId": wsID})
	if th["workspaceId"] != wsID {
		t.Fatalf("thread workspaceId = %v, want %s", th["workspaceId"], wsID)
	}
	return wsID, str(th["id"])
}

func TestIabStateRoutes(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)

	// route: GET /api/iab/host
	h := c.get("/api/iab/host").Want(200).Obj()
	assertShape(t, "host", h, obj{"connected": false, "targets": arr{}, "live": true})
	if n := len(h["targets"].([]any)); n != 0 {
		t.Errorf("targets without a host: %v", h["targets"])
	}

	// route: GET /api/iab/status
	st := c.get("/api/iab/status").Want(200).Obj()
	assertShape(t, "status", st, obj{"targets": arr{}})
	if n := len(st["targets"].([]any)); n != 0 {
		t.Errorf("headless server has bound targets: %v", st)
	}

	// route: GET /api/iab/envs
	ctPatchSettingsReset(t, c, map[string]any{"browser": map[string]any{"environments": []any{
		map[string]any{"id": "ct-work", "name": " Work ", "color": "nope"},
		map[string]any{"id": "ct-work", "name": "Dup id"},
		map[string]any{"id": "Bad ID", "name": "Bad"},
		map[string]any{"id": "ct-x", "name": "work"},
		map[string]any{"id": "ct-empty", "name": "  "},
		map[string]any{"id": "default", "name": "Shadow"},
	}}}, map[string]any{"browser": map[string]any{"environments": []any{}}})
	envs := c.get("/api/iab/envs").Want(200).Obj()
	assertShape(t, "envs", envs, obj{"environments": arr{obj{"id": "string", "name": "string"}}})
	got := envs["environments"].([]any)
	if len(got) != 2 {
		t.Fatalf("environments = %v, want default + Work only (invalid, duplicate and empty rows dropped)", got)
	}
	assertShape(t, "env 0", got[0], obj{"id": "default", "name": "Default"})
	assertShape(t, "env 1", got[1], obj{"id": "ct-work", "name": "Work"})

	// Environment names are validated before anything is opened.
	// route: POST /api/iab/navigate
	r := c.post("/api/iab/navigate", map[string]any{"url": "about:blank", "env": "nope"}).Want(400)
	if e := str(r.Obj()["error"]); e != `No browser environment named "nope". Environments: "default", "Work".` {
		t.Errorf("navigate unknown env error = %q", e)
	}
	// route: POST /api/iab/fetch
	r = c.post("/api/iab/fetch", map[string]any{"urls": []any{"http://127.0.0.1:1/"}, "env": " nope "}).Want(400)
	if e := str(r.Obj()["error"]); !strings.HasPrefix(e, `No browser environment named "nope".`) {
		t.Errorf("fetch unknown env error = %q", e)
	}

	// route: GET /api/iab/profiles
	pr := c.get("/api/iab/profiles").Want(200).Obj()
	assertShape(t, "profiles", pr, obj{"profiles": arr{}})

	// route: POST /api/iab/history
	hs := c.post("/api/iab/history", map[string]any{"source": "safari"}).Want(200).Obj()
	if runtime.GOOS != "darwin" {
		// Reading history is macOS-only: every source gets the same answer.
		const off = "Reading browser history is currently supported on macOS only."
		assertShape(t, "history off macOS", hs, obj{"success": false, "error": off, "entries": arr{}})
		hs = c.post("/api/iab/history", map[string]any{"source": "chrome"}).Want(200).Obj()
		assertShape(t, "history off macOS (chrome)", hs, obj{"success": false, "error": off, "entries": arr{}})
	} else {
		assertShape(t, "history unknown source", hs, obj{"success": false, "error": "Unknown browser source: safari", "entries": arr{}})
		// A chromium source needs a profilePath.
		hs = c.post("/api/iab/history", map[string]any{"source": "chrome"}).Want(200).Obj()
		assertShape(t, "history no profile", hs, obj{"success": false, "error": "profilePath is required", "entries": arr{}})
	}

	// route: POST /api/iab/clipboard
	cb := c.post("/api/iab/clipboard", map[string]any{"action": "read"}).Want(200).Obj()
	assertShape(t, "clipboard read", cb, obj{"success": true, "value": obj{"text": "string", "hasImage": "bool"}})
	// Any other action reads too.
	c.post("/api/iab/clipboard", map[string]any{}).Want(200)
	if ctServer() == "node" {
		// The headless shim's clipboard is a no-op; a real server would
		// overwrite the user's clipboard, so write only runs on node.
		w := c.post("/api/iab/clipboard", map[string]any{"action": "write", "text": "ct"}).Want(200).Obj()
		assertShape(t, "clipboard write", w, obj{"success": true})
	}

	// route: GET /api/iab/pip/frame
	pf := c.get("/api/iab/pip/frame?workspace=" + esc(uniq("ct-ws"))).Want(200).Obj()
	assertShape(t, "pip frame", pf, obj{"success": false, "error": "string"})
	c.get("/api/iab/pip/frame").Want(200)

	// route: POST /api/iab/pip/:action
	ph := c.post("/api/iab/pip/hide", map[string]any{"workspace": uniq("ct-ws")}).Want(200).Obj()
	assertShape(t, "pip hide", ph, obj{"open": false, "workspace?": "string|null"})
	// Unknown actions only report the state.
	pu := c.post("/api/iab/pip/ct-nope", map[string]any{}).Want(200).Obj()
	assertShape(t, "pip unknown", pu, obj{"open": false, "workspace?": "string|null"})
	// show/toggle open no window in the headless server (they were a 500 on
	// the electron shim's window) and report the state.
	for _, a := range []string{"show", "toggle"} {
		r := c.post("/api/iab/pip/"+a, map[string]any{"workspace": uniq("ct-ws")}).Want(200)
		assertShape(t, "pip "+a, r.Obj(), obj{"open": "bool", "workspace?": "string|null"})
		c.post("/api/iab/pip/hide", map[string]any{}).Want(200)
	}
}

// With no in-app browser bound, page ops fail: some with 500 {error}, the
// rest with 200 {success:false, error}.
func TestIabNoTarget(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	ws := uniq("ct-ws")

	type op struct {
		path   string
		body   map[string]any
		status int
	}
	ops := []op{
		// route: POST /api/iab/info
		{"info", nil, 500},
		// route: POST /api/iab/reload
		{"reload", nil, 500},
		// route: POST /api/iab/back
		{"back", nil, 500},
		// route: POST /api/iab/forward
		{"forward", nil, 500},
		// route: POST /api/iab/screenshot
		{"screenshot", nil, 500},
		// route: POST /api/iab/cdp
		{"cdp", map[string]any{"method": "Runtime.evaluate", "params": map[string]any{"expression": "1"}}, 500},
		// route: POST /api/iab/dom-click
		{"dom-click", map[string]any{"ref": "e1"}, 500},
		// route: POST /api/iab/dom-type
		{"dom-type", map[string]any{"ref": "e1", "text": "x"}, 500},
		// route: POST /api/iab/click
		{"click", map[string]any{"selector": "#a"}, 200},
		// route: POST /api/iab/type
		{"type", map[string]any{"selector": "#a", "text": "x"}, 200},
		// route: POST /api/iab/eval
		{"eval", map[string]any{"code": "1"}, 200},
		// route: POST /api/iab/scroll
		{"scroll", map[string]any{"y": 10}, 200},
		// route: POST /api/iab/read-dom
		{"read-dom", nil, 200},
		// route: POST /api/iab/read
		{"read", nil, 200},
		// route: POST /api/iab/viewport
		{"viewport", map[string]any{"width": 400, "height": 300}, 200},
		// route: POST /api/iab/locator
		{"locator", map[string]any{"selector": "#a"}, 200},
		// route: POST /api/iab/upload
		{"upload", map[string]any{"selector": "#f", "file": "/nonexistent"}, 200},
		// route: POST /api/iab/download
		{"download", map[string]any{"url": "http://127.0.0.1:1/x"}, 200},
		// route: POST /api/iab/download-media
		{"download-media", map[string]any{"selector": "img"}, 200},
		// route: POST /api/iab/export
		{"export", map[string]any{"format": "md"}, 200},
		// route: POST /api/iab/export-gsuite
		{"export-gsuite", map[string]any{"type": "docx"}, 200},
		// route: POST /api/iab/get-visible-dom
		{"get-visible-dom", nil, 200},
		// route: POST /api/iab/cua
		{"cua", map[string]any{"action": "click", "x": 1, "y": 1}, 200},
		{"cua", map[string]any{"action": "scroll", "x": 1, "y": 1}, 200},
		{"cua", map[string]any{"action": "type", "text": "x"}, 200},
		{"cua", map[string]any{"action": "keypress", "keys": "Control+a"}, 200},
		// route: POST /api/iab/dialog
		{"dialog", map[string]any{"action": "get"}, 200},
		{"dialog", map[string]any{"action": "watch"}, 200},
		{"dialog", map[string]any{"action": "accept"}, 200},
		{"dialog", map[string]any{"action": "dismiss"}, 200},
	}
	for _, o := range ops {
		for _, withWS := range []bool{false, true} {
			body := map[string]any{}
			for k, v := range o.body {
				body[k] = v
			}
			if withWS {
				body["workspace"] = ws
			}
			r := c.post("/api/iab/"+o.path, body)
			if r.Status != o.status {
				t.Errorf("POST /api/iab/%s %v = %d %s, want %d", o.path, body, r.Status, r.Body, o.status)
				continue
			}
			m := r.Obj()
			if o.status == 200 {
				if m["success"] != false {
					t.Errorf("POST /api/iab/%s %v = %v, want success:false", o.path, body, m)
				}
			}
			e := str(m["error"])
			if !strings.Contains(e, "No in-app browser") {
				t.Errorf("POST /api/iab/%s %v error = %q, want a no-browser error", o.path, body, e)
			} else if withWS && !strings.Contains(e, ws) {
				t.Errorf("POST /api/iab/%s error %q does not name workspace %s", o.path, e, ws)
			}
		}
	}

	// Unknown sub-actions are rejected before any lookup.
	for _, a := range []any{"ct-nope", nil} {
		name := "null"
		if a != nil {
			name = a.(string)
		}
		r := c.post("/api/iab/dialog", map[string]any{"action": a}).Want(400)
		if e := str(r.Obj()["error"]); e != "Unknown dialog action: "+name {
			t.Errorf("dialog %v error = %q", a, e)
		}
		r = c.post("/api/iab/cua", map[string]any{"action": a}).Want(400)
		if e := str(r.Obj()["error"]); e != "Unknown cua action: "+name {
			t.Errorf("cua %v error = %q", a, e)
		}
	}

	// navigate with nothing to open it in.
	r := c.post("/api/iab/navigate", map[string]any{"url": "about:blank", "workspace": ws}).Want(500)
	assertShape(t, "navigate no target", r.Obj(), obj{"error": "string"})

	// Stopping a dialog watch that never started succeeds.
	for _, b := range []map[string]any{{"action": "stop"}, {"action": "stop", "workspace": ws}} {
		assertShape(t, "dialog stop", c.post("/api/iab/dialog", b).Want(200).Obj(), obj{"success": true})
	}

	// route: POST /api/iab/fetch
	assertShape(t, "fetch nothing", c.post("/api/iab/fetch", map[string]any{"urls": []any{}}).Want(200).Obj(), obj{"success": true, "value": arr{}})
	r = c.post("/api/iab/fetch", map[string]any{"url": "http://127.0.0.1:1/", "timeoutMs": 2000})
	r.Want(200)
	f := r.Obj()
	assertShape(t, "fetch url", f, obj{"success": true, "value": arr{obj{"url": "http://127.0.0.1:1/", "error": "string"}}})
	if n := len(f["value"].([]any)); n != 1 {
		t.Errorf("fetch of one url returned %d results", n)
	}
	// With no app the URL comes over HTTP, and the error is the request's
	// (it was "webContents.getTitle is not a function", alma-releases#710).
	if e := str(dig(f, "value", 0, "error")); strings.Contains(e, "not a function") || !strings.HasPrefix(e, "fetch failed: ") {
		t.Errorf("fetch of an unreachable url: error %q, want the request's", e)
	}
}

// POST /api/iab/fetch in the headless server: each URL in a hidden web view
// of the native app (its "scrape" op), else over plain HTTP.
func TestIabFetchHeadless(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.Redirect(w, r, "/page", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<html><head><title>CT Page</title><script>var hidden = 1</script></head>`+
			`<body><h1>Hello</h1><p>from the <b>contract</b> test.</p><p hidden>secret</p></body></html>`)
	}))
	defer site.Close()
	start := site.URL + "/start"

	// No app: over HTTP, redirects followed, the visible text only.
	f := c.post("/api/iab/fetch", map[string]any{"urls": []any{start}, "html": true}).Want(200).Obj()
	assertShape(t, "fetch over http", f, obj{"success": true, "value": arr{obj{"url": start, "finalUrl": site.URL + "/page", "title": "CT Page", "text": "Hello\n\nfrom the contract test.", "html": "string"}}})

	// With the app: the scrape op, in order, nothing over HTTP.
	h := iabHost(t, c, []any{map[string]any{"workspaceId": "ct-fetch", "url": "about:blank", "title": "", "env": "ct-env"}}, 1)
	h.setReply(func(op string, body map[string]any) (any, any, bool) {
		if op != "scrape" {
			return 404, map[string]any{"error": "unexpected op " + op}, true
		}
		u := str(body["url"])
		if strings.HasSuffix(u, "/fail") {
			return 200, map[string]any{"success": false, "error": "The page failed to load: ct", "url": u}, true
		}
		return 200, map[string]any{"success": true, "url": u, "value": map[string]any{"url": u + "#final", "title": "app " + u, "text": "app text"}}, true
	})
	a, b := "https://ct.invalid/a", "https://ct.invalid/fail"
	f = c.post("/api/iab/fetch", map[string]any{"urls": []any{a, b}, "workspace": "ct-fetch", "timeoutMs": 5000}).Want(200).Obj()
	if vals, _ := dig(f, "value").([]any); len(vals) != 2 {
		t.Fatalf("fetch of two urls returned %d results: %v", len(vals), f)
	}
	assertShape(t, "fetch through the app", dig(f, "value", 0), obj{"url": a, "finalUrl": a + "#final", "title": "app " + a, "text": "app text"})
	assertShape(t, "a page the app could not load", dig(f, "value", 1), obj{"url": b, "error": "The page failed to load: ct"})
	reqs := h.requests("scrape")
	if len(reqs) != 2 {
		t.Fatalf("scrape requests = %d, want 2", len(reqs))
	}
	for _, m := range reqs {
		body, _ := m["body"].(map[string]any)
		if str(body["ready"]) == "" || str(body["extract"]) == "" || body["timeoutMs"] != 5000.0 || body["env"] != "ct-env" {
			t.Errorf("scrape request body = %v", body)
		}
	}

	// An app with no web view yet: over HTTP after all.
	h.setReply(func(op string, body map[string]any) (any, any, bool) {
		return 200, map[string]any{"success": false, "error": "No web view is available.", "url": str(body["url"])}, true
	})
	f = c.post("/api/iab/fetch", map[string]any{"urls": []any{start}}).Want(200).Obj()
	assertShape(t, "fetch with no web view", f, obj{"success": true, "value": arr{obj{"url": start, "finalUrl": site.URL + "/page", "title": "CT Page", "text": "Hello\n\nfrom the contract test."}}})
}

// With the native app registered as host and no Electron <webview> bound,
// host ops are forwarded over /ws/iab-host and answered verbatim.
func TestIabNativeHostForwarding(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	wsID, threadID := iabWorkspaceThread(t, c)

	// route: WS /ws/iab-host
	h := iabHost(t, c, []any{
		map[string]any{"workspaceId": "ct-other", "url": "about:blank", "title": "", "env": "default"},
		map[string]any{"url": "no workspace id"},
		nil,
	}, 1)
	welcome := h.p.waitMsg(5*time.Second, "welcome", func(m map[string]any) bool { return m["type"] == "welcome" })
	assertShape(t, "welcome", welcome, obj{"type": "welcome", "version": 1.0, "engine": "string"})

	// route: GET /api/iab/host
	hostState := c.get("/api/iab/host").Want(200).Obj()
	assertShape(t, "host", hostState, obj{"connected": true, "live": true, "targets": arr{obj{"workspaceId": "ct-other", "url": "about:blank", "title": "", "env": "default"}}})

	// route: ALL /api/iab/*
	// route: GET /api/iab/status
	st := c.get("/api/iab/status").Want(200).Obj()
	assertShape(t, "forwarded status", st, obj{"ct": "host", "op": "status", "body": obj{}})

	// A POST op carries the request body.
	// route: POST /api/iab/click
	cl := c.post("/api/iab/click", map[string]any{"selector": "#a", "workspace": "ct-w"}).Want(200).Obj()
	assertShape(t, "forwarded click", cl, obj{"ct": "host", "op": "click", "body": obj{"selector": "#a", "workspace": "ct-w"}})

	// Status and body pass through; a bad status is 200, a missing body {}.
	h.setReply(func(op string, body map[string]any) (any, any, bool) {
		switch str(body["case"]) {
		case "teapot":
			return 418, map[string]any{"error": "ct teapot"}, true
		case "bad-status":
			return 700, map[string]any{"ok": 1}, true
		case "float-status":
			return 201.5, map[string]any{"ok": 2}, true
		case "no-body":
			return 202, nil, true
		}
		return 200, map[string]any{}, true
	})
	// route: POST /api/iab/info
	r := c.post("/api/iab/info", map[string]any{"case": "teapot"}).Want(418)
	assertShape(t, "teapot", r.Obj(), obj{"error": "ct teapot"})
	assertShape(t, "bad status", c.post("/api/iab/info", map[string]any{"case": "bad-status"}).Want(200).Obj(), obj{"ok": 1.0})
	assertShape(t, "float status", c.post("/api/iab/info", map[string]any{"case": "float-status"}).Want(200).Obj(), obj{"ok": 2.0})
	if b := c.post("/api/iab/info", map[string]any{"case": "no-body"}).Want(202).Obj(); len(b) != 0 {
		t.Errorf("missing body = %v, want {}", b)
	}

	// Every host op is forwarded.
	h.setReply(func(op string, body map[string]any) (any, any, bool) { return 200, map[string]any{"op": op}, true })
	for _, op := range []string{
		// route: POST /api/iab/navigate
		"navigate",
		// route: POST /api/iab/reload
		"reload",
		"rebuild",
		// route: POST /api/iab/back
		"back",
		// route: POST /api/iab/forward
		"forward",
		// route: POST /api/iab/screenshot
		"screenshot",
		// route: POST /api/iab/type
		"type",
		// route: POST /api/iab/eval
		"eval",
		// route: POST /api/iab/scroll
		"scroll",
		// route: POST /api/iab/read-dom
		"read-dom",
		// route: POST /api/iab/read
		"read",
		// route: POST /api/iab/viewport
		"viewport",
		// route: POST /api/iab/locator
		"locator",
		// route: POST /api/iab/cdp
		"cdp",
		// route: POST /api/iab/upload
		"upload",
		// route: POST /api/iab/download
		"download",
		// route: POST /api/iab/download-media
		"download-media",
		// route: POST /api/iab/dialog
		"dialog",
		// route: POST /api/iab/export
		"export",
		// route: POST /api/iab/export-gsuite
		"export-gsuite",
		// route: POST /api/iab/cua
		"cua",
		// route: POST /api/iab/get-visible-dom
		"get-visible-dom",
		// route: POST /api/iab/dom-click
		"dom-click",
		// route: POST /api/iab/dom-type
		"dom-type",
		// route: POST /api/iab/pip/:action
		"pip/show",
		"pip/hide",
		"pip/toggle",
		"pip/status",
	} {
		// dialog/cua actions are the host's to validate.
		m := c.post("/api/iab/"+op, map[string]any{"action": "ct-nope"}).Want(200).Obj()
		if m["op"] != op {
			t.Errorf("POST /api/iab/%s = %v, want forwarded", op, m)
		}
	}

	// Server-side routes are not forwarded.
	before := len(h.p.received(func(m map[string]any) bool { return m["type"] == "request" }))
	c.get("/api/iab/envs").Want(200)
	c.get("/api/iab/profiles").Want(200)
	c.post("/api/iab/clipboard", map[string]any{"action": "read"}).Want(200)
	c.post("/api/iab/history", map[string]any{"source": "safari"}).Want(200)
	c.get("/api/iab/pip/frame").Want(200)
	if after := len(h.p.received(func(m map[string]any) bool { return m["type"] == "request" })); after != before {
		t.Errorf("non-host ops reached the host: %v", h.p.received(nil)[before:])
	}

	// thread -> workspace. navigate always maps the thread's workspace
	// (it opens the agent's tab there); other ops only when the host has a
	// tab in that workspace.
	h.setReply(func(op string, body map[string]any) (any, any, bool) { return 200, map[string]any{"body": body}, true })
	// route: POST /api/iab/*
	nv := c.post("/api/iab/navigate", map[string]any{"url": "about:blank", "thread": threadID}).Want(200).Obj()
	assertShape(t, "navigate thread", nv, obj{"body": obj{"url": "about:blank", "thread": threadID, "workspace": wsID}})
	cl = c.post("/api/iab/click", map[string]any{"thread": threadID}).Want(200).Obj()
	assertShape(t, "click thread, no tab", cl, obj{"body": obj{"thread": threadID}})
	// An explicit workspace wins; an unknown thread maps nothing.
	cl = c.post("/api/iab/click", map[string]any{"thread": threadID, "workspace": "ct-explicit"}).Want(200).Obj()
	assertShape(t, "click explicit", cl, obj{"body": obj{"thread": threadID, "workspace": "ct-explicit"}})
	nv = c.post("/api/iab/navigate", map[string]any{"thread": "ct-no-such-thread"}).Want(200).Obj()
	assertShape(t, "navigate unknown thread", nv, obj{"body": obj{"thread": "ct-no-such-thread"}})

	h.p.send(map[string]any{"type": "targets", "targets": []any{map[string]any{"workspaceId": wsID, "url": "https://ct.example/", "title": "CT", "env": "default"}}})
	eventually(t, 5*time.Second, "host targets updated", func() bool {
		ts, _ := c.get("/api/iab/host").Want(200).Obj()["targets"].([]any)
		return len(ts) == 1 && dig(ts, 0, "workspaceId") == wsID
	})
	cl = c.post("/api/iab/click", map[string]any{"thread": threadID}).Want(200).Obj()
	assertShape(t, "click thread, tab", cl, obj{"body": obj{"thread": threadID, "workspace": wsID}})

	// A request pending when the host goes away answers 503.
	h.setReply(func(op string, body map[string]any) (any, any, bool) { return nil, nil, false })
	n0 := len(h.requests("screenshot"))
	type result struct {
		status int
		body   string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		// Not c.do: t.Fatal must not run off the test goroutine.
		resp, err := http.Post(ctBase+"/api/iab/screenshot", "application/json", strings.NewReader("{}"))
		if err != nil {
			done <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		done <- result{status: resp.StatusCode, body: string(b)}
	}()
	eventually(t, 5*time.Second, "screenshot request at the host", func() bool { return len(h.requests("screenshot")) > n0 })
	h.p.close()
	select {
	case r := <-done:
		if r.err != nil || r.status != 503 {
			t.Fatalf("pending request after host close = %d %s %v, want 503", r.status, r.body, r.err)
		}
		var m map[string]any
		json.Unmarshal([]byte(r.body), &m)
		assertShape(t, "host gone", m, obj{"error": "The in-app browser host disconnected."})
	case <-time.After(10 * time.Second):
		t.Fatal("pending request not answered after the host disconnected")
	}
	iabNoHost(t, c)
	if ts := c.get("/api/iab/host").Want(200).Obj()["targets"].([]any); len(ts) != 0 {
		t.Errorf("targets kept after the host left: %v", ts)
	}
	// Back to the server's own (empty) state.
	assertShape(t, "status after host", c.get("/api/iab/status").Want(200).Obj(), obj{"targets": arr{}})
}

// A newer host replaces the previous one, which is closed with 4000.
func TestIabNativeHostReplaced(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	// route: WS /ws/iab-host
	old := iabHost(t, c, []any{map[string]any{"workspaceId": "ct-old"}}, 1)
	nw := iabHost(t, c, nil, 0)
	code, ok := old.p.waitClosed(5 * time.Second)
	if !ok || code != 4000 {
		t.Fatalf("old host close = %v (closed %v), want 4000", code, ok)
	}
	// The newer host starts with no targets and serves requests.
	nw.p.waitMsg(5*time.Second, "welcome", func(m map[string]any) bool { return m["type"] == "welcome" })
	assertShape(t, "host after replace", c.get("/api/iab/host").Want(200).Obj(), obj{"connected": true, "live": true, "targets": arr{}})
	m := c.post("/api/iab/info", map[string]any{}).Want(200).Obj()
	if m["op"] != "info" {
		t.Errorf("info after replace = %v", m)
	}
	if n := len(old.requests("info")); n != 0 {
		t.Errorf("replaced host got %d requests", n)
	}
}

// The phone's live Browser tab: with no host and no page it reports
// unbound; with a host it is relayed to the host.
func TestIabLiveSocket(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	_, threadID := iabWorkspaceThread(t, c)

	// route: WS /ws/iab/:rest
	ph := peerDial(t, "/ws/iab/"+esc(threadID), nil)
	assertShape(t, "unbound status", ph.waitMsg(5*time.Second, "status", func(m map[string]any) bool { return m["type"] == "status" }), obj{"type": "status", "bound": false})
	assertShape(t, "unbound tabs", ph.waitMsg(5*time.Second, "tabs", func(m map[string]any) bool { return m["type"] == "tabs" }), obj{"type": "tabs", "tabs": arr{}, "activeId": ""})
	// Page input with nothing attached is dropped (the socket stays open).
	ph.send(map[string]any{"type": "tap", "x": 1, "y": 1})
	ph.close()
	// An unknown thread is unbound too.
	ph2 := peerDial(t, "/ws/iab/"+esc("ct-no-such-thread"), nil)
	ph2.waitMsg(5*time.Second, "status", func(m map[string]any) bool { return m["type"] == "status" && m["bound"] == false })
	ph2.close()
}

func TestIabLiveRelayedToHost(t *testing.T) {
	c := newClient(t)
	iabNoHost(t, c)
	wsID, threadID := iabWorkspaceThread(t, c)
	h := iabHost(t, c, nil, 0)

	// route: WS /ws/iab/:rest
	ph := peerDial(t, "/ws/iab/"+esc(threadID), nil)
	open := h.p.waitMsg(5*time.Second, "live_open", func(m map[string]any) bool { return m["type"] == "live_open" && m["threadId"] == threadID })
	assertShape(t, "live_open", open, obj{"type": "live_open", "sid": "string", "threadId": threadID, "workspaceId": wsID})
	sid := str(open["sid"])

	// phone -> host
	ph.send(map[string]any{"type": "tap", "x": 3, "y": 4})
	in := h.p.waitMsg(5*time.Second, "live tap", func(m map[string]any) bool { return m["type"] == "live" && dig(m, "msg", "type") == "tap" })
	assertShape(t, "live tap", in, obj{"type": "live", "sid": sid, "msg": obj{"type": "tap", "x": 3.0, "y": 4.0}})
	// host -> phone (only its own sid; malformed relays are dropped)
	h.p.send(map[string]any{"type": "live", "sid": "ct-other", "msg": map[string]any{"type": "page", "url": "ct-wrong"}})
	h.p.send(map[string]any{"type": "live", "sid": sid, "msg": "not an object"})
	h.p.send(map[string]any{"type": "live", "sid": sid, "msg": map[string]any{"type": "page", "url": "https://ct.example/", "title": "CT"}})
	pg := ph.waitMsg(5*time.Second, "page", func(m map[string]any) bool { return m["type"] == "page" })
	assertShape(t, "page", pg, obj{"type": "page", "url": "https://ct.example/", "title": "CT"})
	if n := len(ph.received(func(m map[string]any) bool { return m["url"] == "ct-wrong" })); n != 0 {
		t.Errorf("phone got another session's message")
	}

	// The host leaving tells the phone it is unbound.
	h.p.close()
	ph.waitMsg(5*time.Second, "unbound after host left", func(m map[string]any) bool { return m["type"] == "status" && m["bound"] == false })
	ph.waitMsg(5*time.Second, "empty tabs after host left", func(m map[string]any) bool { return m["type"] == "tabs" })
	iabNoHost(t, c)

	// A phone closing tells a (new) host.
	h2 := iabHost(t, c, nil, 0)
	reopen := h2.p.waitMsg(5*time.Second, "live_open replayed", func(m map[string]any) bool { return m["type"] == "live_open" && m["threadId"] == threadID })
	ph.close()
	h2.p.waitMsg(5*time.Second, "live_close", func(m map[string]any) bool { return m["type"] == "live_close" && m["sid"] == reopen["sid"] })
}

// The hidden WebRTC bridge page and socket require the per-run token.
func TestIabRtcBridgeToken(t *testing.T) {
	c := newClient(t)
	// route: GET /iab-rtc-bridge
	for _, q := range []string{"", "?token=", "?token=ct-bad"} {
		r := c.get("/iab-rtc-bridge" + q).Want(403)
		if len(r.Body) != 0 {
			t.Errorf("GET /iab-rtc-bridge%s body = %q, want empty", q, r.Body)
		}
	}
	// route: WS /ws/iab-rtc-bridge
	for _, q := range []string{"", "?token=ct-bad"} {
		p := peerDial(t, "/ws/iab-rtc-bridge"+q, nil)
		if code, ok := p.waitClosed(5 * time.Second); !ok || code != 4403 {
			t.Errorf("bridge socket%s close = %v (closed %v), want 4403", q, code, ok)
		}
	}
}

// The phone's Simulator screen refuses ids that are not simulator ids
// (a valid id would stream the real simulator, so only bad ids are used).
func TestSimulatorLiveSocketBadID(t *testing.T) {
	// route: WS /ws/simulator/:rest
	for _, id := range []string{"ct%20bad", "android:bad%20name", "..%2F..%2Fetc"} {
		p := peerDial(t, "/ws/simulator/"+id, nil)
		if code, ok := p.waitClosed(5 * time.Second); !ok || code != 4400 {
			t.Errorf("simulator socket %s close = %v (closed %v), want 4400", id, code, ok)
		}
	}
}
