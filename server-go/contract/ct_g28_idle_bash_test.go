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

// G28a, Bash in a Node-less turn: on a fresh lazy server a turn whose model
// calls Bash runs the command in Go with Go's Bash block (the shell, Node's
// child environment with CI=1, the scratch TMPDIR), streams its output as
// tool_output_streaming deltas from Go, and Node never starts. Run alone,
// on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG28IdleBash$' sh server-go/scripts/contract.sh go
func TestCtG28IdleBash(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_GEN_BASH") == "1" || logPath == "" {
		t.Skip("idle Bash: go mode, fresh lazy server, Go's turns and Bash block on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	dir := t.TempDir()
	ws := ctWorkspace(t, c, dir)
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))

	cmd := `printf 'ct-g28-%s-%s|' "$CI" "$DEBIAN_FRONTEND"; pwd; test -d "$TMPDIR" && echo tmp-ok`
	args, _ := json.Marshal(map[string]any{"command": cmd, "description": "contract test"})
	llm.Once(tfStream("ct-g28"), mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: "call_ct_g28", Name: "Bash", Args: string(args)}},
	})
	llm.On(tfStream("ct-g28"), mockllm.Reply{Text: "ct-g28 done"})
	mark := sock.mark()
	evs := turnEvents(t, sock, tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Bash", "Read"},
		"userMessage": tfUser("ct-g28 run it"),
	}), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn: types %v", evTypes(evs))
	}
	tfIdle(t, c, tid)

	want := "ct-g28-1-noninteractive|"
	streamed := false
	for _, m := range sock.since(mark) {
		if m["type"] != "message_delta" || dig(m, "data", "threadId") != tid {
			continue
		}
		ds, _ := dig(m, "data", "deltas").([]any)
		for _, d := range ds {
			if dig(d, "type") == "tool_output_streaming" && dig(d, "toolCallId") == "call_ct_g28" &&
				strings.Contains(str(dig(d, "stream", "stdout")), want) {
				streamed = true
			}
		}
	}
	if !streamed {
		t.Fatalf("no tool_output_streaming delta carried %q", want)
	}
	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 {
		t.Fatalf("%d rows, want 2", len(msgs))
	}
	var out string
	parts, _ := dig(msgs[1], "message", "parts").([]any)
	for _, p := range parts {
		if dig(p, "type") == "tool-Bash" {
			if dig(p, "state") != "output-available" {
				t.Fatalf("Bash part %v", p)
			}
			out = str(dig(p, "output", "stdout"))
		}
	}
	real, _ := os.Readlink(dir)
	if !strings.Contains(out, want) || !strings.Contains(out, "tmp-ok") || (!strings.Contains(out, dir) && (real == "" || !strings.Contains(out, real))) {
		t.Fatalf("Bash output %q", out)
	}
	if assistantText(msgs[1]) != "ct-g28 done" {
		t.Fatalf("reply %v", msgs[1])
	}
	l, _ := os.ReadFile(logPath)
	if strings.Contains(string(l), "runs on Node's tool shell") || strings.Contains(string(l), "[GoBash] thread "+tid+": Node's Bash block") {
		t.Fatalf("Bash went to Node: %s", l)
	}
	g21NoNode(t, logPath, "the Bash turn")
}
