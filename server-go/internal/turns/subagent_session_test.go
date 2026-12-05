package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// Each subagent run names a session of its own under the chat that started
// it, so a gateway keeping a warm session on one account does not send all
// of a chat's concurrent subagents through it (Discord: Swann).
func TestSubagentRunNamesItsOwnSession(t *testing.T) {
	a := subagentRunHeaders(&SubagentRequest{RunID: "task-a", ThreadID: "t1", Headers: map[string]string{"x-service-tier": "priority"}})
	b := subagentRunHeaders(&SubagentRequest{RunID: "task-b", ThreadID: "t1"})
	if a["x-session-id"] != "t1:subagent:task-a" || a["x-service-tier"] != "priority" {
		t.Fatalf("run a: %v", a)
	}
	if b["x-session-id"] != "t1:subagent:task-b" {
		t.Fatalf("run b: %v", b)
	}
	own := map[string]string{"X-Session-Id": "node"}
	if got := subagentRunHeaders(&SubagentRequest{RunID: "task-a", ThreadID: "t1", Headers: own}); got["X-Session-Id"] != "node" || len(got) != 1 {
		t.Fatalf("Node's own id was replaced: %v", got)
	}
	if got := subagentSessionID("", "task-a"); got != "subagent:task-a" {
		t.Fatalf("no parent: %q", got)
	}

	h := subagentSessionHeaders(jsjson.Obj("x-service-tier", "priority"), subagentSessionID("t1", "task-a"))
	if v, _ := h.Get("x-session-id"); v != "t1:subagent:task-a" {
		t.Fatalf("setup headers: %v", h)
	}
	if v, _ := subagentSessionHeaders(nil, "s").Get("x-session-id"); v != "s" {
		t.Fatal("setup without headers")
	}
}
