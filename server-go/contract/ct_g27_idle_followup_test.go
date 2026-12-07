//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G27 slice 3, the late-steer follow-up while Node is idle: on a fresh lazy
// server a steer sent after a Node-less turn's last steering check (its
// finish held, ct-hold-finish) is left at the turn's end; settleTurnEnd's
// follow-up turn (turns/settle.go, a userMessage-less steering-followup
// send under a claim) runs as a Node-less turn too, and Node never starts.
// Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG27IdleFollowUp$' sh server-go/scripts/contract.sh go
func TestCtG27IdleFollowUp(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GO_STARTED_TURN") == "1" ||
		os.Getenv("ALMA_NODE_TURN_SETTLE") == "1" || os.Getenv("ALMA_NODE_LOCAL_STEER") == "1" || logPath == "" {
		t.Skip("idle follow-up: go mode, fresh lazy server, Go's turns on")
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

	llm.On(tfStream("ct-g27f-in"), mockllm.Reply{Text: "ct-g27f steer reply"})
	llm.On(tfStream("ct-g27f-base"), mockllm.Reply{Text: "ct-g27f base reply"})
	held0 := logCount("finish held")
	tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Read"},
		"userMessage": tfUser("ct-g27f-base ct-hold-finish"),
	})
	eventually(t, 15*time.Second, "finish held", func() bool { return logCount("finish held") > held0 })
	tfSend(sock, "steer_generation", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser("ct-g27f-in now"), "enabledMCPServerIds": []any{}})
	eventually(t, 30*time.Second, "late steer answered", func() bool {
		if b24Generating(t, c, tid) {
			return false
		}
		ids, rows := tfRows(t, c, tid)
		return len(ids) == 4 && assistantText(rows[ids[3]]) == "ct-g27f steer reply"
	})
	tfIdle(t, c, tid)
	<-time.After(1500 * time.Millisecond) // no further turn
	tfIdle(t, c, tid)
	g21NoNode(t, logPath, "follow-up")

	for _, needle := range []string{
		"[Steering] thread " + tid + ": follow-up turn started from Go",
		"[GoIdle] thread " + tid + ": steering-followup turn inherits the last interactive turn's settings",
	} {
		if n := logCount(needle); n != 1 {
			t.Errorf("log: %q seen %d times, want 1", needle, n)
		}
	}
	if n := logCount("turn end settled in Go (steers 1, follow-up true"); n != 1 {
		t.Errorf("%d settles with the late steer's follow-up logged, want 1", n)
	}
	if n := logCount("[GoIdle] send "); n != 2 {
		t.Errorf("%d idle sends logged, want the base turn's and the follow-up's", n)
	}
	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d sends went to Node", n)
	}
	// The follow-up sends the base turn's tools.
	var sets []string
	for _, rq := range llm.Requests() {
		if rq.IsGeneration() && rq.Stream {
			sets = append(sets, ctToolNames(&rq))
		}
	}
	if len(sets) != 2 || sets[0] == "" || sets[1] != sets[0] {
		t.Fatalf("turn tool lists %q, want the base turn's twice", sets)
	}
}
