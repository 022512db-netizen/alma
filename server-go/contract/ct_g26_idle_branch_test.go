//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G26, a retry, an edit and a regenerate of an idle thread run as Node-less
// turns (threads/idleturn.go sendBranch, server/idledrive.go): on a fresh
// lazy server, Node never starts. A retry of the answer whose first attempt
// streams nothing (the next attempt in its slot); an edit of the question; a turn that gives up after empty streams,
// then a regenerate from the end; an edit that gives up the same way, then
// a Retry naming the trailing user message (the WS handler's conversion to
// a regenerate). Run alone, on a fresh server:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG26IdleBranch$' sh server-go/scripts/contract.sh go
func TestCtG26IdleBranch(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" ||
		os.Getenv("ALMA_GO_TURN_BEGIN") == "0" || os.Getenv("ALMA_GO_IDLE_TURN") == "0" || os.Getenv("ALMA_NODE_LOCAL_RETRY") == "1" || logPath == "" {
		t.Skip("idle branches: go mode, fresh lazy server, Go's turns on")
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := ctWorkspace(t, c, t.TempDir())
	newThread := func() string {
		return str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	}
	logCount := func(s string) int {
		b, _ := os.ReadFile(logPath)
		return strings.Count(string(b), s)
	}
	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	user := func(text string) map[string]any {
		return map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}}
	}
	// run sends a frame and waits for its turn's end: the final assistant
	// row (completed) or "" (a give-up's generation_error).
	run := func(name, tid string, data map[string]any, wantDone bool) (string, []map[string]any) {
		t.Helper()
		data["threadId"], data["model"], data["enabledMCPServerIds"] = tid, model, []any{}
		evs := turnEvents(t, sock, tfSend(sock, "generate_response", data), tid)
		done := indexOf(evs, 0, isType("generation_completed"))
		if wantDone != (done >= 0) {
			t.Fatalf("%s: types %v", name, evTypes(evs))
		}
		g21NoNode(t, logPath, name)
		if done < 0 {
			return "", evs
		}
		return str(dig(evs[done], "data", "assistantMessageId")), evs
	}
	added := func(evs []map[string]any) string {
		if ids := tfAdded(evs, "user"); len(ids) == 1 {
			return ids[0]
		}
		return ""
	}
	answer := func(name, tid, id, want string) {
		t.Helper()
		if _, rows := tfRows(t, c, tid); assistantText(rows[id]) != want {
			t.Fatalf("%s: answer %q, want %q", name, assistantText(rows[id]), want)
		}
	}
	path := func(name, tid string, want ...string) {
		t.Helper()
		if ap := t2ActivePath(t, c, tid); !tfEq(ap, want) {
			t.Fatalf("%s: activePath %v, want %v", name, ap, want)
		}
	}

	// 1. A retry of the answer, its first attempt empty.
	tid := newThread()
	llm.Once(tfStream("ct-g26 first"), mockllm.Reply{Text: "First answer"})
	llm.Once(tfStream("ct-g26 first"), mockllm.Reply{})
	llm.On(tfStream("ct-g26 first"), mockllm.Reply{Text: "Retried answer"})
	u, a1, _ := tfTurn(t, sock, tid, model, "ct-g26 first")
	rolled0 := logCount(" retried as Node-less turn ")
	// The empty attempt wrote no row (TestCtGenB25SendRetryEdit): nothing
	// to roll back; the next attempt takes a1's slot.
	a2, _ := run("retry", tid, map[string]any{"retryOfMessageId": a1}, true)
	if n := logCount(" retried as Node-less turn ") - rolled0; n != 1 {
		t.Fatalf("retry: %d Node-less retries logged, want 1", n)
	}
	answer("retry", tid, a2, "Retried answer")
	path("retry", tid, u, a2)
	if all := tfAll(t, c, tid); !tfEq(all, []string{u, a1, a2}) {
		t.Fatalf("retry: all rows %v (u %s a1 %s a2 %s)", all, u, a1, a2)
	}

	// 2. An edit of the question.
	llm.On(tfStream("ct-g26 edited"), mockllm.Reply{Text: "Answer to the edit"})
	a3, evs := run("edit", tid, map[string]any{"userMessage": user("ct-g26 edited"), "replaceMessageId": u}, true)
	u2 := added(evs)
	if u2 == "" || u2 == u {
		t.Fatalf("edit: user row %q (was %s)", u2, u)
	}
	answer("edit", tid, a3, "Answer to the edit")
	path("edit", tid, u2, a3)
	if all := tfAll(t, c, tid); len(all) != 5 {
		t.Fatalf("edit: all rows %v", all)
	}
	full := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if tails, _ := dig(full, "metadata", "savedTails").(map[string]any); tails == nil || tails[u] == nil {
		t.Fatalf("edit: savedTails %v has no tail for %s", dig(full, "metadata", "savedTails"), u)
	}

	// 3. A turn that gives up after empty streams, then a regenerate.
	tid = newThread()
	for range 3 {
		llm.Once(tfStream("ct-g26 lost"), mockllm.Reply{})
	}
	llm.On(tfStream("ct-g26 lost"), mockllm.Reply{Text: "Regenerated answer"})
	_, evs = run("give-up", tid, map[string]any{"userMessage": user("ct-g26 lost")}, false)
	lost := added(evs)
	if indexOf(evs, 0, isType("generation_error")) < 0 || lost == "" {
		t.Fatalf("give-up: types %v", evTypes(evs))
	}
	path("give-up", tid, lost)
	a4, evs := run("regenerate", tid, map[string]any{"regenerate": true}, true)
	if len(tfAdded(evs, "user")) != 0 {
		t.Fatalf("regenerate: a user row was added: %v", evTypes(evs))
	}
	answer("regenerate", tid, a4, "Regenerated answer")
	path("regenerate", tid, lost, a4)

	// 4. An edit that gives up, then a Retry of the trailing user message.
	for range 3 {
		llm.Once(tfStream("ct-g26 again"), mockllm.Reply{})
	}
	llm.On(tfStream("ct-g26 again"), mockllm.Reply{Text: "Answered again"})
	_, evs = run("edit give-up", tid, map[string]any{"userMessage": user("ct-g26 again"), "replaceMessageId": lost}, false)
	again := added(evs)
	path("edit give-up", tid, again)
	conv0 := logCount("Retry of trailing user message " + again + " → regenerate from the end")
	a5, _ := run("trailing retry", tid, map[string]any{"retryOfMessageId": again}, true)
	if logCount("Retry of trailing user message "+again+" → regenerate from the end")-conv0 != 1 {
		t.Fatal("trailing retry: the conversion was not logged")
	}
	answer("trailing retry", tid, a5, "Answered again")
	path("trailing retry", tid, again, a5)

	if n := logCount("Node prepares it"); n != 0 {
		t.Fatalf("%d idle sends went to Node", n)
	}
	time.Sleep(500 * time.Millisecond)
	g21NoNode(t, logPath, "after the branches")
}
