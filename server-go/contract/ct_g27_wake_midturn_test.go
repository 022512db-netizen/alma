//go:build contract

package contract

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G27, Node woken in the middle of a Node-less turn: on a fresh lazy server
// a turn runs without Node; while its finish is held (ct-hold-finish) a
// request no Go route takes wakes Node through the proxy, and /ws/threads'
// bridge to Node is held (ALMA_CT_UPSTREAM_HOLD=threads:<ms>), so the
// turn's end state is broadcast while the local hub is off and Node's
// bridge is not up yet. Before, those broadcasts failed (wshub: upstream is
// not connected), the end state was never written and the turn ended in an
// error; now they wait for the bridge (threads.Service.Broadcast). Run alone,
// on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_CT_UPSTREAM_HOLD=threads:3000 CT_RUN='^TestCtG27WakeMidTurn$' sh server-go/scripts/contract.sh go
func TestCtG27WakeMidTurn(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || logPath == "" ||
		!strings.HasPrefix(os.Getenv("ALMA_CT_UPSTREAM_HOLD"), "threads:") {
		t.Skip("wake mid-turn: go mode, fresh lazy server, ALMA_CT_UPSTREAM_HOLD=threads:<ms>")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	readLog := func() string { b, _ := os.ReadFile(logPath); return string(b) }
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))

	llm.On(tfStream("ct-g27w"), mockllm.Reply{Text: "ct-g27w reply"})
	mark := sock.mark()
	tfSend(sock, "generate_response", map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{"Read"},
		"userMessage": tfUser("ct-g27w ct-hold-finish"),
	})
	eventually(t, 15*time.Second, "finish held", func() bool { return strings.Contains(readLog(), "finish held") })
	g21NoNode(t, logPath, "the turn")
	woke := make(chan error, 1)
	go func() {
		hc := &http.Client{Timeout: 60 * time.Second}
		resp, err := hc.Post(ctBase+"/api/ct-g27w-wake-node", "application/json", strings.NewReader(`{"wake":true}`))
		if err == nil {
			resp.Body.Close()
		}
		woke <- err
	}()
	sock.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	sock.waitFor(mark, 10*time.Second, "thread_generating false", func(m map[string]any) bool {
		return m["type"] == "thread_generating" && dig(m, "data", "id") == tid && dig(m, "data", "isGenerating") == false
	})
	if err := <-woke; err != nil {
		t.Fatalf("the wake request: %v", err)
	}
	tfIdle(t, c, tid)
	l := readLog()
	if !strings.Contains(l, "[GoLazy] wake proxy") {
		t.Fatalf("Node was not woken through the proxy")
	}
	if !strings.Contains(l, "broadcast waited for Node's bridge (Node woke)") {
		t.Fatalf("no broadcast waited for the bridge: the wake did not land in the window")
	}
	// A failed end-state write logs "(Node sends it)" / "(Node writes it)" / "end-state:".
	for _, bad := range []string{"(Node sends it)", "(Node writes it)", ": end-state: "} {
		if strings.Contains(l, bad) {
			t.Fatalf("an end-state write failed while Node woke (%q)", bad)
		}
	}
	ids, rows := tfRows(t, c, tid)
	if len(ids) != 2 || assistantText(rows[ids[1]]) != "ct-g27w reply" {
		t.Fatalf("rows %v", ids)
	}
}
