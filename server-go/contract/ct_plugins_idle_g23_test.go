//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestCtPluginsIdleG23: the plugin POSTs (and GET /api/plugin-themes/:id)
// with no plugin activated answer as Node's in every mode; a lazy go server
// with no plugin on disk wakes no Node for them (server/g23_plugins.go),
// and the answers it gave match Node's once Node is up. Run alone on a
// fresh lazy server Node never starts before the wake:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtPluginsIdleG23$' sh scripts/contract.sh go
func TestCtPluginsIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	ws := wsDial(t, "/ws/settings")

	type call struct {
		method, path string
		body         any
		status       int
		want         string // "" = compared with Node's only
	}
	calls := []call{
		{"POST", "/api/plugins/respond", nil, 400, `{"error":"requestId is required"}`},
		{"POST", "/api/plugins/respond", map[string]any{"requestId": ""}, 400, `{"error":"requestId is required"}`},
		{"POST", "/api/plugins/respond", map[string]any{"requestId": "ct-g23-r", "value": "x"}, 200, `{"success":false}`},
		{"POST", "/api/plugins/progress/cancel", map[string]any{"progressId": 3}, 400, `{"error":"progressId is required"}`},
		{"POST", "/api/plugins/progress/cancel", map[string]any{"progressId": "ct-g23-p"}, 200, `{"success":false}`},
		{"POST", "/api/plugins/execute-command", map[string]any{}, 400, `{"error":"commandId is required"}`},
		{"POST", "/api/plugins/execute-command", map[string]any{"commandId": "ct.g23 \"<x>\" é", "args": []any{1}, "detach": true}, 404, `{"error":"Command not found: ct.g23 \"<x>\" é"}`},
		{"POST", "/api/plugins/statusbar/execute", map[string]any{"pluginId": "p"}, 400, `{"error":"command is required"}`},
		{"POST", "/api/plugins/statusbar/execute", map[string]any{"pluginId": "p", "command": "ct.g23"}, 200, `{"success":true}`},
		{"POST", "/api/plugin-sign-in/prompts/ct-g23/complete", map[string]any{"callbackUrl": "http://localhost/?code=1"}, 400, `{"ok":false,"error":"This sign-in has already finished or timed out."}`},
		{"POST", "/api/plugin-sign-in/prompts/ct-g23/cancel", nil, 200, `{"ok":false}`},
		{"GET", "/api/plugin-themes/ct-g23:night", nil, 404, `{"error":"Theme not found"}`},
		{"POST", "/api/plugin-themes/ct-g23:night/apply", nil, 404, `{"error":"Theme not found"}`},
		{"POST", "/api/hooks/app-will-quit", nil, 200, ""},
	}
	do := func(k call) *ctResp {
		if k.method == "GET" {
			return c.get(k.path)
		}
		return c.post(k.path, k.body)
	}
	first := make([]*ctResp, len(calls))
	for i, k := range calls {
		first[i] = do(k)
		got := strings.TrimSpace(string(first[i].Body))
		if first[i].Status != k.status || (k.want != "" && got != k.want) {
			t.Fatalf("%s %s %v: %d %s, want %d %s", k.method, k.path, k.body, first[i].Status, got, k.status, k.want)
		}
	}
	if fresh {
		if got := strings.TrimSpace(string(first[len(first)-1].Body)); got != `{"hooks":0,"cancel":false}` {
			t.Fatalf("app-will-quit: %s", got)
		}
	}
	mark := ws.mark()
	if got := strings.TrimSpace(string(c.post("/api/plugin-themes/clear", nil).Want(200).Body)); got != `{"success":true}` {
		t.Fatalf("clear: %s", got)
	}
	ws.waitFor(mark, 5*time.Second, "plugin_theme_cleared", isType("plugin_theme_cleared"))
	if fresh {
		g21NoNode(t, logf, "plugin POSTs")
	}
	ctG22WakeNode(c)
	for i, k := range calls {
		again := do(k)
		if again.Status != first[i].Status || string(again.Body) != string(first[i].Body) {
			t.Fatalf("%s %s: idle %d %s, Node's %d %s", k.method, k.path, first[i].Status, first[i].Body, again.Status, again.Body)
		}
	}
	mark = ws.mark()
	c.post("/api/plugin-themes/clear", nil).Want(200)
	ws.waitFor(mark, 5*time.Second, "plugin_theme_cleared (Node)", isType("plugin_theme_cleared"))
}
