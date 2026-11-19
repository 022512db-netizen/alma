//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(cloudflare admission): a Task subagent on a
// cloudflare-ai-gateway provider runs its model loop in Go, and a manual
// compaction whose summary model is one summarises with Go's model. Only
// server.ts's getAIModel builds the type (the gateway path picks the
// Anthropic, Google or OpenAI Responses client); ai-model.ts's getRawAIModel
// throws "Unsupported provider type": a Task naming such a model is
// refused (taskResolve: not available) and an agent profile pinning one
// falls back to the parent's model before Go is asked. The pinned and
// profile variants pin those: the first runs no subagent, the second's runs
// on the parent's custom provider.
// contract/testdata/cloudflare-admission.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCloudflareAdmission sh scripts/contract.sh node
//	CT_RUN=TestCloudflareAdmission sh scripts/contract.sh go
//	ALMA_NODE_CLOUDFLARE_ADMISSION=1 CT_RUN=TestCloudflareAdmission sh scripts/contract.sh go
func TestCloudflareAdmission(t *testing.T) {
	c := newClient(t)
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	var lines []string
	// runs: subagents that run at all (the pinned Task is refused);
	// inherited: those on the cloudflare model.
	runs, inherited := 0, 0
	for _, tc := range []struct {
		label, path, model, how string
		kind                    mockllm.Kind
	}{
		{"openai pinned", "/v1/acct/gw/openai", "mock-cf-oai", "pinned", mockllm.KindChat},
		{"openai profile", "/v1/acct/gw/openai", "mock-cf-oai", "profile", mockllm.KindChat},
		{"anthropic inherited", "/v1/acct/gw/anthropic", "mock-cf-ant", "inherited", mockllm.KindAnthropic},
		{"google inherited", "/v1/acct/gw/google-ai-studio/v1beta", "mock-cf-goo", "inherited", mockllm.KindGoogle},
		{"openai inherited", "/v1/acct/gw/openai", "mock-cf-oai", "inherited", mockllm.KindResponses},
	} {
		switch tc.how {
		case "inherited":
			runs++
			inherited++
		case "profile":
			runs++
		}
		llm := ctLLM(t)
		typed := b6Provider(t, c, "cloudflare-ai-gateway", llm.URL+tc.path, tc.model, nil)
		parent := typed
		if tc.how != "inherited" {
			parent = b5Provider(t, c, llm, "custom", map[string]any{"apiFormat": "openai-chat"}, nil)
		}
		tag := uniq("ct-cfadm")
		subPrompt := "SUBTASK " + tag
		taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
		switch tc.how {
		case "pinned":
			taskArgs += `,"model":"` + typed + `"`
		case "profile":
			agentID := "ct-cf-profile"
			ctPatchSettingsUndo(t, c, map[string]any{"agents": map[string]any{
				"enabled": true, "subagents": true,
				"profiles": []any{map[string]any{
					"id": agentID, "name": "CT CF Profile", "executionMode": "general-purpose", "enabled": true,
					"prompt": "Contract agent.", "model": typed,
				}},
			}})
			taskArgs += `,"agent_id":"` + agentID + `"`
		}
		taskArgs += `}`
		parentCall, subCall := "call_parent_task", "call_sub_bash"
		subFinal := "SUBRESULT " + tag
		isParent := func(r *mockllm.Request) bool { return bytes.Contains(r.Body, []byte(tag+"-go")) }
		isSub := func(r *mockllm.Request) bool {
			return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) && !isParent(r)
		}
		hasResult := func(r *mockllm.Request, call string) bool {
			return r.HasToolResult(call) || bytes.Contains(r.Body, []byte(`"functionResponse"`))
		}
		llm.On(func(r *mockllm.Request) bool { return isSub(r) && hasResult(r, subCall) }, mockllm.Reply{Text: subFinal})
		llm.Once(func(r *mockllm.Request) bool { return isSub(r) && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
		})
		llm.On(func(r *mockllm.Request) bool { return r.Stream && isParent(r) && hasResult(r, parentCall) }, mockllm.Reply{Text: "parent done " + tag})
		llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: taskArgs}},
		})

		tid := str(ctThread(t, c, map[string]any{"model": parent})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, parent, tag+"-go"), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", tc.label, evTypes(evs))
		}
		var sub []mockllm.Request
		for _, r := range llm.Requests() {
			if isSub(&r) {
				sub = append(sub, r)
			}
		}
		lines = append(lines, fmt.Sprintf("%s subagent requests=%d", tc.label, len(sub)))
		for i := range sub {
			lines = append(lines, cloudflareRequestLines(tc.kind, fmt.Sprintf("%s req%d", tc.label, i), &sub[i], tag)...)
		}
		parentFollow := false
		for _, r := range llm.Requests() {
			if r.Stream && isParent(&r) && hasResult(&r, parentCall) && bytes.Contains(r.Body, []byte(subFinal)) {
				parentFollow = true
			}
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", tc.label, parentFollow, len(msgs)))
	}

	// A manual compaction on a thread whose model (the summary model) is a
	// cloudflare gateway's Anthropic route: getAIModel's object summarises.
	llm := ctLLM(t)
	model := b6Provider(t, c, "cloudflare-ai-gateway", llm.URL+"/v1/acct/gw/anthropic", "mock-cf-sum", nil)
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact")
	}
	for i := 0; i < 3; i++ {
		text := fmt.Sprintf("ct-cfadm-seed-%d hello", i) + c5Pad
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		},
			mockllm.Reply{Text: fmt.Sprintf("ct-cfadm-reply-%d", i) + c5Pad})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}
	llm.Once(isSummary, mockllm.Reply{Text: "## ct-cfadm-summary"})
	mark := ws.mark()
	ans := c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{}).Want(200).Obj()
	ws.waitFor(mark, 30*time.Second, "context_compacted", func(m map[string]any) bool {
		return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
	})
	lines = append(lines, fmt.Sprintf("compact answer success=%v compactedCount=%v error=%v", ans["success"], ans["compactedCount"], ans["error"]))
	var sums []mockllm.Request
	for _, q := range llm.Requests() {
		if isSummary(&q) {
			sums = append(sums, q)
		}
	}
	lines = append(lines, fmt.Sprintf("compact summary requests=%d", len(sums)))
	for i := range sums {
		lines = append(lines, cloudflareRequestLines(mockllm.KindAnthropic, fmt.Sprintf("compact summary req%d", i), &sums[i], "")...)
	}
	goldenCompare(t, "cloudflare-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		// Go's Task run and executeAgent's fallback each log a blocker: count subagents.
		kept := map[string]bool{}
		for _, m := range regexp.MustCompile(`\[Subagent ([^\]]+)\] runs in Node: provider-type:cloudflare-ai-gateway`).FindAllStringSubmatch(log, -1) {
			kept[m[1]] = true
		}
		lent := strings.Count(log, "[compactcallback] thread "+tid+":")
		goCompacts := strings.Count(log, "[ManualCompact] thread "+tid+": Go compacts")
		off := os.Getenv("ALMA_NODE_CLOUDFLARE_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
		goMode := ctServer() == "go"
		t.Logf("subagents run in Go: %d, in Node (provider-type:cloudflare-ai-gateway): %d; Go compactions: %d, summary calls lent to Node: %d", inGo, len(kept), goCompacts, lent)
		// The profile variant's subagent runs on the parent's custom model, in Go either way.
		if goMode && !off && (inGo != runs || len(kept) != 0 || goCompacts != 1 || lent != 0) {
			t.Errorf("go mode: %d of %d subagents ran in Go, %d kept in Node by provider type; %d Go compactions, %d summary calls lent to Node", inGo, runs, len(kept), goCompacts, lent)
		}
		if goMode && off && (inGo != runs-inherited || len(kept) != inherited || lent != 1) {
			t.Errorf("kill switch: %d subagents ran in Go (want %d), %d of %d kept in Node by provider-type:cloudflare-ai-gateway, %d summary calls lent to Node (want 1)", inGo, runs-inherited, len(kept), inherited, lent)
		}
		if !goMode && inGo != 0 {
			t.Errorf("%d subagents ran in Go outside go mode", inGo)
		}
	}
}

// cloudflareRequestLines: a gateway request on its route's wire.
func cloudflareRequestLines(kind mockllm.Kind, label string, r *mockllm.Request, tag string) []string {
	switch kind {
	case mockllm.KindGoogle:
		return googleRequestLines(label, r, tag)
	case mockllm.KindResponses:
		return aihubmixRequestLines(label, r, tag)
	}
	if tag == "" {
		tag = "\x00"
	}
	return admissionRequestLines(label, r, tag)
}
