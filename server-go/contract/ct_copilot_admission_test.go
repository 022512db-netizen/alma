//go:build contract

package contract

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(copilot admission): a Task subagent that inherits a copilot
// parent model runs its model loop in Go, and a manual compaction whose
// summary model is copilot summarises with Go's model. Both are server.ts's
// getAIModel (the Copilot SDK, Responses for GPT-5 and later but gpt-5-mini);
// Go builds it while it owns the accounts. A preferred copilot model
// (ai-model.ts's createOpenAI on Copilot's model catalog) stays in Node, so
// no variant pins one. Copilot's API is the suite's auth mock: a fake token
// exchange, and /api.githubcopilot.com/{chat/completions,responses} go to
// mockllm.
// contract/testdata/copilot-admission.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCopilotAdmission sh scripts/contract.sh node
//	CT_RUN=TestCopilotAdmission sh scripts/contract.sh go
//	ALMA_NODE_COPILOT_ADMISSION=1 CT_RUN=TestCopilotAdmission sh scripts/contract.sh go
func TestCopilotAdmission(t *testing.T) {
	c := newClient(t)
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	auth := ctAuthServer(t)
	llm := ctLLM(t)
	target, _ := url.Parse(llm.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	auth.on("GET", "/api.github.com/copilot_internal/v2/token", func(w http.ResponseWriter, r *http.Request, _ string) {
		if r.Header.Get("Authorization") != "token gho_ct_adm" {
			ctAuthWrite(w, 401, map[string]any{"message": "Bad credentials"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"token": "cop-adm", "expires_at": time.Now().Add(time.Hour).Unix(), "refresh_in": 1500})
	})
	for _, p := range []string{"/api.githubcopilot.com/chat/completions", "/api.githubcopilot.com/responses"} {
		auth.on("POST", p, func(w http.ResponseWriter, r *http.Request, body string) {
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/v1" + strings.TrimPrefix(r.URL.Path, "/api.githubcopilot.com")
			r2.Body = io.NopCloser(strings.NewReader(body))
			r2.ContentLength = int64(len(body))
			proxy.ServeHTTP(w, r2)
		})
	}
	t.Cleanup(func() { c.del("/api/copilot/accounts/ct-gh-adm") })
	c.post("/api/copilot/accounts", map[string]any{"accessToken": "gho_ct_adm", "username": "ct-gh-adm"}).Want(200)
	copilotModel := func(model string) string {
		id := uniq("ct-copadm")
		c.post("/api/providers", map[string]any{
			"id": id, "name": "CT copilot admission", "type": "copilot", "enabled": true, "models": []string{model},
		}).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true}}
		c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
		return id + ":" + model
	}

	var lines []string
	runs := 0
	for _, tc := range []struct {
		model string
		kind  mockllm.Kind
	}{
		{"gpt-4o", mockllm.KindChat},
		{"claude-sonnet-4.5", mockllm.KindChat},
		{"gpt-5.2", mockllm.KindResponses},
	} {
		runs++
		model := copilotModel(tc.model)
		label := tc.model + " inherited"
		tag := uniq("ct-copadm")
		subPrompt := "SUBTASK " + tag
		taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"}`
		parentCall, subCall := "call_parent_task", "call_sub_bash"
		subFinal := "SUBRESULT " + tag
		isParent := func(r *mockllm.Request) bool { return bytes.Contains(r.Body, []byte(tag+"-go")) }
		isSub := func(r *mockllm.Request) bool {
			return r.Stream && bytes.Contains(r.Body, []byte(subPrompt)) && !isParent(r)
		}
		llm.On(func(r *mockllm.Request) bool { return isSub(r) && r.HasToolResult(subCall) }, mockllm.Reply{Text: subFinal})
		llm.Once(func(r *mockllm.Request) bool { return isSub(r) && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: subCall, Name: "Bash", Args: `{"command":"echo ` + tag + `-sub-ok","description":"contract test"}`}},
		})
		llm.On(func(r *mockllm.Request) bool { return r.Stream && isParent(r) && r.HasToolResult(parentCall) }, mockllm.Reply{Text: "parent done " + tag})
		llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
			ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: taskArgs}},
		})

		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-go"), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", label, evTypes(evs))
		}
		var sub []mockllm.Request
		parentFollow := false
		for _, r := range llm.Requests() {
			if isSub(&r) {
				sub = append(sub, r)
			} else if r.Stream && isParent(&r) && r.HasToolResult(parentCall) && bytes.Contains(r.Body, []byte(subFinal)) {
				parentFollow = true
			}
		}
		lines = append(lines, fmt.Sprintf("%s subagent requests=%d", label, len(sub)))
		for i := range sub {
			lines = append(lines, copilotRequestLines(tc.kind, fmt.Sprintf("%s req%d", label, i), &sub[i], tag)...)
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", label, parentFollow, len(msgs)))
	}

	// A manual compaction on a thread whose model (the summary model) is copilot's.
	model := copilotModel("gpt-4o")
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	seed := uniq("ct-copadm-seed")
	isSummary := func(q *mockllm.Request) bool {
		return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact") && bytes.Contains(q.Body, []byte(seed))
	}
	for i := 0; i < 3; i++ {
		text := fmt.Sprintf("%s-%d hello", seed, i) + c5Pad
		llm.Once(func(q *mockllm.Request) bool {
			return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
		},
			mockllm.Reply{Text: fmt.Sprintf("ct-copadm-reply-%d", i) + c5Pad})
		evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}
	llm.Once(isSummary, mockllm.Reply{Text: "## ct-copadm-summary"})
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
		lines = append(lines, copilotRequestLines(mockllm.KindChat, fmt.Sprintf("compact summary req%d", i), &sums[i], "")...)
	}
	goldenCompare(t, "copilot-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		kept := map[string]bool{}
		for _, m := range regexp.MustCompile(`\[Subagent ([^\]]+)\] runs in Node: provider-type:copilot`).FindAllStringSubmatch(log, -1) {
			kept[m[1]] = true
		}
		lent := strings.Count(log, "[compactcallback] thread "+tid+":")
		goCompacts := strings.Count(log, "[ManualCompact] thread "+tid+": Go compacts")
		off := os.Getenv("ALMA_NODE_COPILOT_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
		goMode := ctServer() == "go"
		t.Logf("subagents run in Go: %d, in Node (provider-type:copilot): %d; Go compactions: %d, summary calls lent to Node: %d", inGo, len(kept), goCompacts, lent)
		if goMode && !off && (inGo != runs || len(kept) != 0 || goCompacts != 1 || lent != 0) {
			t.Errorf("go mode: %d of %d subagents ran in Go, %d kept in Node by provider type; %d Go compactions, %d summary calls lent to Node", inGo, runs, len(kept), goCompacts, lent)
		}
		if goMode && off && (inGo != 0 || len(kept) != runs || lent != 1) {
			t.Errorf("kill switch: %d subagents ran in Go (want 0), %d of %d kept in Node by provider-type:copilot, %d summary calls lent to Node (want 1)", inGo, len(kept), runs, lent)
		}
		if !goMode && inGo != 0 {
			t.Errorf("%d subagents ran in Go outside go mode", inGo)
		}
	}
}

// copilotRuntimeRE masks the user-agent's runtime (the machine's Node).
var copilotRuntimeRE = regexp.MustCompile(`runtime/\S+`)

// copilotRequestLines: a copilot request on its API's wire, plus
// createCopilotFetch's headers.
func copilotRequestLines(kind mockllm.Kind, label string, r *mockllm.Request, tag string) []string {
	var out []string
	if kind == mockllm.KindResponses {
		out = aihubmixRequestLines(label, r, tag)
	} else {
		t := tag
		if t == "" {
			t = "\x00"
		}
		out = admissionRequestLines(label, r, t)
	}
	var hs []string
	for _, h := range []string{"x-initiator", "openai-intent", "copilot-integration-id", "editor-version", "copilot-vision-request", "user-agent"} {
		hs = append(hs, h+"="+copilotRuntimeRE.ReplaceAllString(r.Header.Get(h), "runtime/*"))
	}
	return append(out, label+" copilot "+strings.Join(hs, " "))
}
