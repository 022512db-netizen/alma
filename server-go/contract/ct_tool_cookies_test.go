//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

func TestCtToolCookies(t *testing.T) {
	c := newClient(t)
	dom := strings.ReplaceAll(uniq("ct"), "-", "") + ".example"
	sub := "www." + dom
	t.Cleanup(func() { c.del("/api/tool-cookies?domain=" + esc(dom)) })

	// route: POST /api/tool-cookies
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"cookies": map[string]any{}}} {
		r := c.post("/api/tool-cookies", bad).Want(400).Obj()
		assertShape(t, "POST invalid", r, obj{"success": false, "error": "Invalid cookie format: expected an array"})
	}
	r := c.post("/api/tool-cookies", map[string]any{"cookies": []any{
		map[string]any{"name": "a", "value": "1", "domain": "." + dom},
		map[string]any{"name": "b", "value": 2, "domain": sub, "path": "/p", "secure": true, "httpOnly": true, "sameSite": "lax", "expirationDate": 4102444800},
		map[string]any{"name": "skip-no-domain", "value": "x"},
		map[string]any{"value": "x", "domain": dom},
		"junk",
	}}).Want(200).Obj()
	assertShape(t, "import", r, obj{"success": true, "importedCount": 2.0})

	// route: GET /api/tool-cookies
	all := c.get("/api/tool-cookies").Want(200).Obj()
	assertShape(t, "list", all, obj{"success": true, "cookies": arr{obj{
		"name": "string", "value": "string", "domain": "string", "path": "string", "secure": "bool", "httpOnly": "bool", "hostOnly": "bool", "sameSite": "string",
	}}})
	// ?domain= matches that domain and its subdomains.
	got := c.get("/api/tool-cookies?domain=" + esc(dom)).Want(200).Obj()["cookies"].([]any)
	if len(got) != 2 {
		t.Fatalf("cookies for %s: %v", dom, got)
	}
	if only := c.get("/api/tool-cookies?domain=" + esc(sub)).Want(200).Obj()["cookies"].([]any); len(only) != 1 || findBy(only, "name", "b") == nil {
		t.Fatalf("cookies for %s: %v", sub, only)
	}
	a, b := findBy(got, "name", "a"), findBy(got, "name", "b")
	assertShape(t, "cookie a", a, obj{"value": "1", "domain": "." + dom, "path": "/", "secure": false, "httpOnly": false, "hostOnly": false, "sameSite": "unspecified"})
	assertShape(t, "cookie b", b, obj{"value": "2", "domain": sub, "path": "/p", "secure": true, "httpOnly": true, "hostOnly": true, "sameSite": "lax", "expirationDate": 4102444800.0})
	if a["expirationDate"] != nil {
		t.Fatalf("session cookie has expirationDate: %v", a)
	}
	// Upsert by name/domain/path.
	r = c.post("/api/tool-cookies", map[string]any{"cookies": []any{map[string]any{"name": "a", "value": "changed", "domain": "." + dom}}}).Want(200).Obj()
	if r["importedCount"] != 1.0 {
		t.Fatalf("upsert: %v", r)
	}
	got = c.get("/api/tool-cookies?domain=" + esc(dom)).Want(200).Obj()["cookies"].([]any)
	if len(got) != 2 || findBy(got, "name", "a")["value"] != "changed" {
		t.Fatalf("after upsert: %v", got)
	}

	// route: DELETE /api/tool-cookies
	r = c.del("/api/tool-cookies?domain=" + esc(dom)).Want(200).Obj()
	assertShape(t, "clear", r, obj{"success": true, "clearedCount": 2.0})
	if got := c.get("/api/tool-cookies?domain=" + esc(dom)).Want(200).Obj()["cookies"].([]any); len(got) != 0 {
		t.Fatalf("after clear: %v", got)
	}
	r = c.del("/api/tool-cookies?domain=" + esc(dom)).Want(200).Obj()
	if r["clearedCount"] != 0.0 {
		t.Fatalf("clear again: %v", r)
	}
	// DELETE without a domain clears the whole jar; not exercised, since
	// other tests may hold cookies.
}

// TestCtToolCookiesWebFetch: headless WebFetch sends the jar's cookies, and
// sees every write through the routes at once (in Go mode the Go server
// writes tool-cookies.json and drops Node's copy through the bridge).
func TestCtToolCookiesWebFetch(t *testing.T) {
	c := newClient(t)
	var mu sync.Mutex
	seen := map[string]string{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = r.Header.Get("Cookie")
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, strings.Repeat("ct tool cookie page body. ", 8))
	}))
	defer site.Close()
	const host = "127.0.0.1"
	base := "/" + uniq("ctck")
	name := strings.ReplaceAll(uniq("ck"), "-", "")
	t.Cleanup(func() { c.del("/api/tool-cookies?domain=" + host) })

	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	// fetch runs one WebFetch turn for base+page and returns the Cookie
	// header the page got.
	fetch := func(page string) string {
		t.Helper()
		th := ctThread(t, c, map[string]any{"model": model})
		tid := str(th["id"])
		ws := wsDial(t, "/ws/threads")
		callID := "call_" + strings.ReplaceAll(uniq("wf"), "-", "")
		marker := "ct-webfetch-" + callID
		llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(callID) }, mockllm.Reply{Text: "fetched."})
		llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), marker) }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: callID, Name: "WebFetch", Args: fmt.Sprintf(`{"url":%q,"prompt":"read the page"}`, site.URL+base+page)}},
		})
		// generate() with WebFetch selected (it is not in the always-on set).
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": []string{"WebFetch"},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": marker + " fetch it"}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn did not complete; types %v", evTypes(evs))
		}
		mu.Lock()
		defer mu.Unlock()
		got, ok := seen[base+page]
		if !ok {
			for _, r := range llm.RequestsOf(mockllm.KindChat) {
				if r.Stream && strings.Contains(r.LastUserText(), marker) {
					t.Fatalf("WebFetch never reached the page; tools offered %v", r.ToolNames())
				}
			}
			t.Fatalf("WebFetch never reached the page")
		}
		return got
	}
	set := func(value string) {
		t.Helper()
		r := c.post("/api/tool-cookies", map[string]any{"cookies": []any{map[string]any{"name": name, "value": value, "domain": host, "path": base}}}).Want(200).Obj()
		if r["importedCount"] != 1.0 {
			t.Fatalf("import: %v", r)
		}
	}
	want := func(header, value string) {
		t.Helper()
		has := false
		for _, kv := range strings.Split(header, "; ") {
			if strings.HasPrefix(kv, name+"=") {
				if value == "" || kv != name+"="+value {
					t.Fatalf("Cookie %q, want %s=%s", header, name, value)
				}
				has = true
			}
		}
		if value != "" && !has {
			t.Fatalf("Cookie %q lacks %s=%s", header, name, value)
		}
	}

	// route: POST /api/tool-cookies
	set("one")
	want(fetch("/a"), "one")
	// Node read the jar for that fetch; the next write must reach it.
	set("two")
	want(fetch("/b"), "two")
	// route: DELETE /api/tool-cookies
	r := c.del("/api/tool-cookies?domain=" + host).Want(200).Obj()
	if r["clearedCount"] != 1.0 {
		t.Fatalf("clear: %v", r)
	}
	want(fetch("/c"), "")
}
