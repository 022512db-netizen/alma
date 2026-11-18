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

// A Bash command the analyzer flags locally (^kill\s, not a write), so the
// card comes up with no AI analysis; it runs harmlessly.
const apCmd = "kill -0 2147483646 || echo ct-kill-done"

// apSkip: the card tests need ALMA_TOOL_APPROVAL=ask on the server
// (CT_TOOL_APPROVAL=ask sh scripts/contract.sh ...).
func apSkip(t *testing.T) {
	if os.Getenv("ALMA_CT_TOOL_APPROVAL") != "ask" {
		t.Skip("needs CT_TOOL_APPROVAL=ask")
	}
}

type apRig struct {
	t     *testing.T
	c     *ctClient
	llm   *mockllm.Server
	model string
	wsp   string
	ap    *ctWS
	ws    *ctWS
}

func newAPRig(t *testing.T) *apRig {
	apSkip(t)
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	wsp := ctWorkspace(t, c, t.TempDir())
	return &apRig{t: t, c: c, llm: llm, model: model, wsp: str(wsp["id"]), ap: wsDial(t, "/ws/handoff/tool-approvals"), ws: wsDial(t, "/ws/threads")}
}

// turn starts a turn on a new thread whose model loads Bash, then calls
// calls in turn (one per step), then says done. It returns the thread id and
// the /ws/threads mark.
func (r *apRig) turn(tag string, calls ...mockllm.ToolCall) (string, int) {
	tid := str(ctThread(r.t, r.c, map[string]any{"model": r.model, "workspaceId": r.wsp})["id"])
	load := mockllm.ToolCall{ID: "call_" + tag + "_load", Name: "Bash", Args: `{}`}
	prev := load.ID
	r.llm.Once(func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), tag) && !q.HasToolResult(load.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
	for _, call := range calls {
		call, after := call, prev
		r.llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && q.HasToolResult(after) && !q.HasToolResult(call.ID)
		}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{call}})
		prev = call.ID
	}
	last := prev
	r.llm.On(func(q *mockllm.Request) bool { return q.Stream && q.HasToolResult(last) }, mockllm.Reply{Text: tag + " done"})
	return tid, generate(r.t, r.ws, tid, r.model, tag)
}

func apBash(id, cmd string) mockllm.ToolCall {
	b, _ := json.Marshal(map[string]any{"command": cmd, "description": "ct approval"})
	return mockllm.ToolCall{ID: id, Name: "Bash", Args: string(b)}
}

// apNorm is v as JSON with the request id and decision time masked.
func apNorm(v any, id string) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	s := strings.TrimSuffix(buf.String(), "\n")
	if id != "" {
		s = strings.ReplaceAll(s, id, "<id>")
	}
	return s
}

// show waits for the next card and checks it and the handoff list.
func (r *apRig) show(mark int, tid, callID, cmd string) string {
	r.t.Helper()
	m := r.ap.waitFor(mark, 30*time.Second, "show "+callID, func(m map[string]any) bool {
		return isType("show")(m) && dig(m, "request", "metadata", "toolCallId") == callID
	})
	id := str(dig(m, "request", "requestId"))
	if !strings.HasPrefix(id, "tool-approval-") {
		r.t.Fatalf("request id %q", id)
	}
	msg := "Execute: " + cmd + "\nCommand:\n" + cmd + "\nRisk level: MEDIUM" // filter(Boolean) drops the blank lines
	want := apNorm(map[string]any{"type": "show", "request": map[string]any{
		"requestId": "<id>", "source": "bash", "title": "Allow Bash Command?", "message": msg,
		"confirmLabel": "Allow", "cancelLabel": "Deny", "type": "warning", "threadId": tid,
		"metadata": map[string]any{"toolCallId": callID, "riskLevel": "medium", "command": cmd, "isSubagent": false},
	}}, "")
	if got := apNorm(m, id); got != want {
		r.t.Fatalf("show:\n got %s\nwant %s", got, want)
	}
	list := r.c.get("/api/handoff/tool-approvals").Want(200).Arr()
	if len(list) != 1 || apNorm(list[0], id) != apNorm(m["request"], id) { // one card at a time: the tool waits
		r.t.Fatalf("pending list %v", list)
	}
	return id
}

func (r *apRig) answer(id string, response map[string]any) {
	r.t.Helper()
	if res := r.c.post("/api/handoff/tool-approvals", map[string]any{"requestId": id, "response": response}).Want(200).Obj(); res["ok"] != true {
		r.t.Fatalf("answer %v", res)
	}
}

func (r *apRig) resolved(mark int, id, want string) {
	r.t.Helper()
	m := r.ap.waitFor(mark, 30*time.Second, "resolved", func(m map[string]any) bool {
		return isType("resolved")(m) && dig(m, "decision", "requestId") == id
	})
	if got := apNorm(m, id); got != want {
		r.t.Fatalf("resolved:\n got %s\nwant %s", got, want)
	}
	for _, p := range r.c.get("/api/handoff/tool-approvals").Want(200).Arr() {
		if dig(p, "requestId") == id {
			r.t.Fatalf("%s still pending after resolve", id)
		}
	}
	// A second answer finds nobody waiting.
	r.c.post("/api/handoff/tool-approvals", map[string]any{"requestId": id, "response": map[string]any{"action": "deny"}}).Want(409)
}

// results are the tool results the model got back, by call id.
func (r *apRig) results(callID string) map[string]string {
	r.t.Helper()
	out := map[string]string{}
	for _, q := range r.llm.RequestsOf(mockllm.KindChat) {
		if !q.Stream || !q.HasToolResult(callID) {
			continue
		}
		var body any
		_ = json.Unmarshal(q.Body, &body)
		var walk func(v any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if id, ok := x["tool_call_id"].(string); ok {
					if s, ok := x["content"].(string); ok {
						out[id] = s
					} else {
						b, _ := json.Marshal(x["content"])
						out[id] = string(b)
					}
				}
				for _, e := range x {
					walk(e)
				}
			case []any:
				for _, e := range x {
					walk(e)
				}
			}
		}
		walk(body)
	}
	return out
}

// part is the persisted tool part of callID: its state, error text and
// approval decision (decidedAt checked and masked).
func (r *apRig) part(tid, callID string) string {
	r.t.Helper()
	for _, m := range r.c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		parts, _ := dig(m, "message", "parts").([]any)
		for _, p := range parts {
			if dig(p, "toolCallId") != callID {
				continue
			}
			d, _ := dig(p, "approvalDecision").(map[string]any)
			if d != nil {
				if n, ok := d["decidedAt"].(float64); !ok || n < 1e12 {
					r.t.Fatalf("decidedAt %v", d["decidedAt"])
				}
				d["decidedAt"] = "<t>"
			}
			return apNorm(map[string]any{"state": dig(p, "state"), "errorText": dig(p, "errorText"), "approvalDecision": d}, "")
		}
	}
	r.t.Fatalf("no persisted part %s", callID)
	return ""
}

func (r *apRig) completed(mark int, tid string) {
	r.t.Helper()
	evs := turnEvents(r.t, r.ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		r.t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
}

// TestCtToolApprovalApprove: a Bash call that needs approval shows a card;
// allow_once runs it, and the part carries the decision.
func TestCtToolApprovalApprove(t *testing.T) {
	// The rig and its helpers exercise these:
	// route: WS /ws/handoff/tool-approvals
	// route: GET /api/handoff/tool-approvals
	// route: POST /api/handoff/tool-approvals
	r := newAPRig(t)
	amark := r.ap.mark()
	tid, mark := r.turn("ct-ap-approve", apBash("call_ap_ok", apCmd))
	id := r.show(amark, tid, "call_ap_ok", apCmd)
	r.answer(id, map[string]any{"action": "allow_once", "reason": "ignored"})
	r.resolved(amark, id, `{"decision":{"action":"allow_once","approved":true,"reason":"approved","requestId":"<id>"},"type":"resolved"}`)
	r.completed(mark, tid)
	if got := r.results("call_ap_ok")["call_ap_ok"]; !strings.Contains(got, `"stdout":"ct-kill-done\n"`) {
		t.Fatalf("tool result %s", got)
	}
	if got, want := r.part(tid, "call_ap_ok"), `{"approvalDecision":{"action":"allow_once","decidedAt":"<t>"},"errorText":null,"state":"output-available"}`; got != want {
		t.Fatalf("part:\n got %s\nwant %s", got, want)
	}
}

// TestCtToolApprovalDeny: deny_with_reason keeps the command from running and
// hands the reason to the model; a plain deny gives the bare text.
func TestCtToolApprovalDeny(t *testing.T) {
	r := newAPRig(t)
	amark := r.ap.mark()
	tid, mark := r.turn("ct-ap-deny", apBash("call_ap_no1", apCmd), apBash("call_ap_no2", apCmd))
	id := r.show(amark, tid, "call_ap_no1", apCmd)
	r.answer(id, map[string]any{"action": "deny_with_reason", "reason": "  not now  "})
	r.resolved(amark, id, `{"decision":{"action":"deny_with_reason","approved":false,"denyReason":"not now","reason":"rejected","requestId":"<id>"},"type":"resolved"}`)
	id2 := r.show(amark, tid, "call_ap_no2", apCmd)
	r.answer(id2, map[string]any{"action": "deny"})
	r.resolved(amark, id2, `{"decision":{"action":"deny","approved":false,"reason":"rejected","requestId":"<id>"},"type":"resolved"}`)
	r.completed(mark, tid)
	res := r.results("call_ap_no2")
	for call, want := range map[string]string{
		"call_ap_no1": "[Bash Permission] Command denied by user: not now",
		"call_ap_no2": "[Bash Permission] Command denied by user.",
	} {
		if got := res[call]; !strings.Contains(got, want) || strings.Contains(got, "ct-kill-done") {
			t.Errorf("%s result %q, want %q", call, got, want)
		}
	}
	for call, want := range map[string]string{
		"call_ap_no1": `{"approvalDecision":{"action":"deny_with_reason","decidedAt":"<t>","reason":"not now"},"errorText":"[Bash Permission] Command denied by user: not now","state":"output-error"}`,
		"call_ap_no2": `{"approvalDecision":{"action":"deny","decidedAt":"<t>"},"errorText":"[Bash Permission] Command denied by user.","state":"output-error"}`,
	} {
		if got := r.part(tid, call); got != want {
			t.Errorf("%s part:\n got %s\nwant %s", call, got, want)
		}
	}
}

// TestCtToolApprovalAlways: allow_always lets the thread's later Bash calls
// through with no card; another thread still asks.
func TestCtToolApprovalAlways(t *testing.T) {
	r := newAPRig(t)
	amark := r.ap.mark()
	const cmd2 = "kill -0 2147483645 || echo ct-kill-two"
	tid, mark := r.turn("ct-ap-always", apBash("call_ap_al1", apCmd), apBash("call_ap_al2", cmd2))
	id := r.show(amark, tid, "call_ap_al1", apCmd)
	r.answer(id, map[string]any{"action": "allow_always"})
	r.resolved(amark, id, `{"decision":{"action":"allow_always","approved":true,"reason":"approved","requestId":"<id>"},"type":"resolved"}`)
	amark = r.ap.mark()
	r.completed(mark, tid)
	if msgs := r.ap.since(amark); len(msgs) != 0 {
		t.Fatalf("granted thread raised %v", msgs)
	}
	res := r.results("call_ap_al2")
	if !strings.Contains(res["call_ap_al1"], "ct-kill-done") || !strings.Contains(res["call_ap_al2"], "ct-kill-two") {
		t.Fatalf("results %v", res)
	}
	// The grant approved the second call before the analyzer ran
	// (approvalWithoutAsking; Go's peek in go mode), so its part records
	// no decision.
	if got, want := r.part(tid, "call_ap_al2"), `{"approvalDecision":null,"errorText":null,"state":"output-available"}`; got != want {
		t.Fatalf("granted part:\n got %s\nwant %s", got, want)
	}

	tid2, mark2 := r.turn("ct-ap-always-other", apBash("call_ap_al3", apCmd))
	id3 := r.show(amark, tid2, "call_ap_al3", apCmd)
	r.answer(id3, map[string]any{"action": "deny"})
	r.completed(mark2, tid2)
}

// TestCtToolApprovalAbort: stopping the turn while the card waits takes the
// card down (reason aborted), and the command never runs.
func TestCtToolApprovalAbort(t *testing.T) {
	r := newAPRig(t)
	amark := r.ap.mark()
	tid, mark := r.turn("ct-ap-abort", apBash("call_ap_ab", apCmd))
	id := r.show(amark, tid, "call_ap_ab", apCmd)
	tfSend(r.ws, "stop_generation", map[string]any{"threadId": tid})
	r.resolved(amark, id, `{"decision":{"action":"deny","approved":false,"reason":"aborted","requestId":"<id>"},"type":"resolved"}`)
	evs := turnEvents(t, r.ws, mark, tid)
	if indexOf(evs, 0, isType("generation_stopped", "generation_completed")) < 0 {
		t.Fatalf("turn types %v", evTypes(evs))
	}
	if res := r.results("call_ap_ab"); strings.Contains(res["call_ap_ab"], "ct-kill-done") {
		t.Fatalf("ran after the stop: %v", res)
	}
}
