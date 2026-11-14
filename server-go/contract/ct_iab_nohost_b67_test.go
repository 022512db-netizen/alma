//go:build contract

package contract

import (
	"strconv"
	"strings"
	"testing"
)

// TestCtIabNoHostB67 pins each /api/iab/<op> answer with no native host and
// no <webview> (the headless server): the exact error, its status and
// envelope, odd workspace values, unknown cua/dialog actions, status, and
// the paths and methods Express routes differently.
func TestCtIabNoHostB67(t *testing.T) {
	// route: GET /api/iab/status
	// route: POST /api/iab/info
	// route: POST /api/iab/cua
	// route: POST /api/iab/dialog
	c := newClient(t)
	iabNoHost(t, c)
	var lines []string
	add := func(name string, r *ctResp) {
		lines = append(lines, name+": "+strconv.Itoa(r.Status)+" "+strings.TrimSpace(string(r.Body)))
	}
	ops := []string{"info", "reload", "back", "forward", "screenshot", "cdp", "dom-click", "dom-type",
		"click", "type", "eval", "scroll", "read-dom", "read", "viewport", "locator", "upload", "download",
		"download-media", "export", "export-gsuite", "get-visible-dom"}
	for _, op := range ops {
		add(op, c.post("/api/iab/"+op, map[string]any{"selector": "#a"}))
		add(op+" ws", c.post("/api/iab/"+op, map[string]any{"workspace": "ct-ws"}))
	}
	for i, ws := range []any{5, true, []any{"a", nil, 2}, map[string]any{"x": 1}, 0, "", false, nil} {
		add("workspace "+strconv.Itoa(i), c.post("/api/iab/info", map[string]any{"workspace": ws}))
		add("workspace "+strconv.Itoa(i)+" (catch)", c.post("/api/iab/read", map[string]any{"workspace": ws}))
	}
	add("no body", c.post("/api/iab/info", nil))
	add("thread only", c.post("/api/iab/read", map[string]any{"thread": "ct-no-such-thread"}))
	for _, a := range []any{"click", "double_click", "move", "scroll", "type", "keypress", "drag", "", nil, []any{"click"}, 3} {
		add("cua "+jsonish(a), c.post("/api/iab/cua", map[string]any{"action": a, "keys": map[string]any{}}))
	}
	add("cua no action", c.post("/api/iab/cua", map[string]any{}))
	for _, a := range []any{"watch", "get", "accept", "dismiss", "stop", "STOP", nil, []any{"stop"}} {
		add("dialog "+jsonish(a), c.post("/api/iab/dialog", map[string]any{"action": a, "workspace": "w"}))
	}
	add("dialog no action", c.post("/api/iab/dialog", nil))
	add("status", c.get("/api/iab/status"))
	add("status slash", c.get("/api/iab/status/"))
	r := c.do("HEAD", "/api/iab/status", nil)
	lines = append(lines, "status head: "+strconv.Itoa(r.Status)+" "+strconv.Itoa(len(r.Body)))
	add("mixed case", c.post("/API/Iab/Read", nil))
	add("trailing slash", c.post("/api/iab/back/", nil))
	add("status post", c.post("/api/iab/status", nil))
	add("info get", c.get("/api/iab/info"))
	add("info put", c.put("/api/iab/info", map[string]any{}))
	goldenCompare(t, "iab_nohost_b67.golden", lines)
}

func jsonish(v any) string { return jsonStr(v) }
