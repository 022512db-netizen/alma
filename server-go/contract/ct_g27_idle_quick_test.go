//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G27 slice 4, a Quick Chat send while Node is idle: on a fresh lazy server
// a generate_response with fromQuickChat and the client's pre-warmed
// Hummingbird context runs as a Node-less turn: the context is rendered in
// Go and put before the user's text, the system prompt ends with the
// Hummingbird guidance, and Node never starts. Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG27IdleQuickChat$' sh server-go/scripts/contract.sh go
func TestCtG27IdleQuickChat(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GO_STARTED_TURN") == "1" ||
		os.Getenv("ALMA_NODE_TURN_HUMMINGBIRD") == "1" || logPath == "" {
		t.Skip("idle QuickChat: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))

	llm.On(tfStream("ct-g27q ask"), mockllm.Reply{Text: "ct-g27q answer"})
	evs := turnEvents(t, sock, tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Read"},
		"userMessage": tfUser("ct-g27q ask"), "fromQuickChat": true,
		"hummingbirdContext": map[string]any{
			"frontApp":  map[string]any{"appName": "ct-g27q App", "bundleId": "com.example.ctq", "windowTitle": "Draft <1>"},
			"traversal": map[string]any{"content": "ct-g27q screen & text", "source": "ax", "pid": 1, "truncated": false, "durationMs": 1},
		},
	}), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("quick chat turn: types %v", evTypes(evs))
	}
	tfIdle(t, c, tid)
	g21NoNode(t, logPath, "quick chat")

	if n := logCount("[GoIdle] thread " + tid + ": QuickChat send, Hummingbird context of "); n != 1 {
		t.Fatalf("%d QuickChat renders logged, want 1", n)
	}
	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d sends went to Node", n)
	}
	var body string
	for _, rq := range llm.Requests() {
		if rq.IsGeneration() && rq.Stream {
			body = string(rq.Body)
		}
	}
	snippet := `<front-app name=\"ct-g27q App\" bundle-id=\"com.example.ctq\" window=\"Draft &lt;1&gt;\"/>\n<context>\nct-g27q screen &amp; text\n</context>\n\n`
	if !strings.Contains(body, snippet) {
		t.Fatalf("request lacks the rendered context:\n%.3000s", body)
	}
	if !strings.Contains(body, `<hummingbird_context_guidance>`) {
		t.Fatalf("request lacks the Hummingbird guidance")
	}
	// The stored user row keeps the user's own text.
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 2 {
		t.Fatalf("rows %v", ids)
	}
	if u, _ := json.Marshal(rows[ids[0]]); strings.Contains(string(u), "front-app") || !strings.Contains(string(u), "ct-g27q ask") {
		t.Fatalf("user row %s", u)
	}
}
