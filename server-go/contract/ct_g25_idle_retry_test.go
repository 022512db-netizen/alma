//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G25, the retry shell of a Node-less turn (turns/localretry.go): on a
// fresh lazy server a plain send whose attempts fail is retried in Go, and
// Node never starts. First a provider that answers 503 until the provider
// client's own retries are spent, then answers: one backoff, the reply.
// Then two empty streams before an answer: the empty attempts' rows are
// discarded, the third attempt answers. Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG25IdleRetry$' sh server-go/scripts/contract.sh go
func TestCtG25IdleRetry(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_LOCAL_RETRY") == "1" || logPath == "" {
		t.Skip("idle retry: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	th := ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})
	tid := str(th["id"])

	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	send := func(tag string) int {
		mark := sock.mark()
		sock.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": tag}}},
		}})
		return mark
	}
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	for i, tc := range []struct {
		name, tag, reply string
		fails            []mockllm.Reply
		waits, retried   int
	}{
		{"503", "ct-g25-retry overloaded", "Answered after a backoff",
			[]mockllm.Reply{{Status: 503, ErrorMessage: "ct-g25 overloaded"}, {Status: 503, ErrorMessage: "ct-g25 overloaded"}, {Status: 503, ErrorMessage: "ct-g25 overloaded"}}, 1, 1},
		{"empty", "ct-g25-retry empty", "Answered after two empty streams",
			[]mockllm.Reply{{Text: ""}, {Text: ""}}, 0, 2},
	} {
		for _, f := range tc.fails {
			llm.Once(tfStream(tc.tag), f)
		}
		llm.On(tfStream(tc.tag), mockllm.Reply{Text: tc.reply, Usage: &mockllm.Usage{Input: 30, Output: 5}})
		waits0, retried0 := logCount("[RETRY] Waiting "), logCount(" retried as Node-less turn ")
		mark := send(tc.tag)
		evs := turnEvents(t, sock, mark, tid)
		done := indexOf(evs, 0, isType("generation_completed"))
		if done < 0 || dig(evs[done], "data", "turnEndReason") != "stop" {
			t.Fatalf("%s: types %v", tc.name, evTypes(evs))
		}
		if indexOf(evs, 0, isType("generation_error")) >= 0 {
			t.Fatalf("%s: a generation_error before the retry answered: %v", tc.name, evTypes(evs))
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		if len(msgs) != 2*(i+1) {
			t.Fatalf("%s: %d messages persisted, want %d", tc.name, len(msgs), 2*(i+1))
		}
		if last := msgs[len(msgs)-1]; dig(last, "message", "role") != "assistant" || assistantText(last) != tc.reply {
			t.Fatalf("%s: last message %v", tc.name, last)
		}
		full := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
		if ap, _ := dig(full, "metadata", "activePath").([]any); len(ap) != 2*(i+1) || ap[len(ap)-1] != dig(msgs[len(msgs)-1], "id") {
			t.Fatalf("%s: activePath %v", tc.name, dig(full, "metadata", "activePath"))
		}
		if full["isGenerating"] == true {
			t.Fatalf("%s: the thread is still generating", tc.name)
		}
		if n := logCount("[RETRY] Waiting ") - waits0; n != tc.waits {
			t.Fatalf("%s: %d backoffs logged, want %d", tc.name, n, tc.waits)
		}
		if n := logCount(" retried as Node-less turn ") - retried0; n != tc.retried {
			t.Fatalf("%s: %d Node-less retries logged, want %d", tc.name, n, tc.retried)
		}
		g21NoNode(t, logPath, tc.name+" retry")
	}
	if n := logCount("without the retry shell"); n != 0 {
		t.Fatalf("%d turns ended without the retry shell", n)
	}
	time.Sleep(500 * time.Millisecond)
	g21NoNode(t, logPath, "after the retries")
}
