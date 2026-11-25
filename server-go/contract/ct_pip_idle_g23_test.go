//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
)

// TestCtPipIdleG23: GET /api/pip/frame for an item the stack does not hold
// and POST /api/pip/move's checks answer as Node's in every mode; on a
// fresh lazy server Go answers them (server/g23_pip.go) without starting
// Node, and Node answers the same once up:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtPipIdleG23$' sh scripts/contract.sh go
func TestCtPipIdleG23(t *testing.T) {
	c := newClient(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	type call struct {
		method, path string
		body         any
		status       int
		want         string // "" = exact only on a fresh server (an earlier test may have opened the panel)
	}
	const xy = `{"error":"x and y (numbers) are required"}`
	calls := []call{
		{"GET", "/api/pip/frame?item=ct-g23-none", nil, 200, `{"success":false,"error":"No such PIP item"}`},
		{"GET", "/api/pip/frame", nil, 200, `{"success":false,"error":"No such PIP item"}`},
		{"POST", "/api/pip/move", nil, 400, xy},
		{"POST", "/api/pip/move", map[string]any{"x": 1}, 400, xy},
		{"POST", "/api/pip/move", map[string]any{"x": "1", "y": 2}, 400, xy},
		{"POST", "/api/pip/move", map[string]any{"x": 1, "y": nil}, 400, xy},
		{"POST", "/api/pip/move", map[string]any{"x": 40, "y": 60.5}, 200, ""},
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
		want := k.want
		if want == "" && fresh {
			want = `{"moved":false,"bounds":null}`
		}
		if first[i].Status != k.status || (want != "" && got != want) {
			t.Fatalf("%s %s %v: %d %s, want %d %s", k.method, k.path, k.body, first[i].Status, got, k.status, want)
		}
	}
	if fresh {
		g21NoNode(t, logf, "pip frame/move")
	}
	ctG22WakeNode(c)
	for i, k := range calls {
		if k.want == "" && !fresh {
			continue
		}
		again := do(k)
		if again.Status != first[i].Status || string(again.Body) != string(first[i].Body) {
			t.Fatalf("%s %s: idle %d %s, Node's %d %s", k.method, k.path, first[i].Status, first[i].Body, again.Status, again.Body)
		}
	}
}
