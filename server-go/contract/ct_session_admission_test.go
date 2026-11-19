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

// go-bridge(session admission): a Task subagent on an opencode-go or
// claude-subscription provider runs its model loop in Go, and a manual
// compaction whose summary model is one summarises with Go's model. Both
// types name a session after the thread server.ts's getAIModel was given:
// opencode-go's x-opencode-session, claude-subscription's cloaking session
// (X-Claude-Code-Session-Id). An inherited parent model and a summary model
// carry the thread; a preferred model (ai-model.ts's getRawAIModel, built
// with none) gets a random opencode-go session, and a preferred
// claude-subscription one stays in Node (it would reach the SDK's own base
// URL, so no variant pins one). Claude's API is the suite's auth mock, which
// hands /api.anthropic.com/v1/messages to mockllm; its tokens are fakes.
// contract/testdata/session-admission.golden.txt is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestSessionAdmission sh scripts/contract.sh node
//	CT_RUN=TestSessionAdmission sh scripts/contract.sh go
//	ALMA_NODE_OPENCODE_GO_ADMISSION=1 CT_RUN=TestSessionAdmission sh scripts/contract.sh go
//	ALMA_NODE_CLAUDE_SUB_ADMISSION=1 CT_RUN=TestSessionAdmission sh scripts/contract.sh go
func TestSessionAdmission(t *testing.T) {
	c := newClient(t)
	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	auth := ctAuthServer(t)
	claudeLLM := ctLLM(t)
	target, _ := url.Parse(claudeLLM.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	auth.on("POST", "/api.anthropic.com/v1/messages", func(w http.ResponseWriter, r *http.Request, body string) {
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/v1/messages"
		r2.Body = io.NopCloser(strings.NewReader(body))
		r2.ContentLength = int64(len(body))
		proxy.ServeHTTP(w, r2)
	})
	t.Cleanup(func() { c.del("/api/claude-subscription/tokens") })
	c.post("/api/claude-subscription/tokens", map[string]any{
		"access_token": "ct-sub-a", "refresh_token": "ct-sub-r", "expires_at": 4102444800000, "account_uuid": "acct-ct",
	}).Want(200)
	claudeModel := func() string {
		const model = "claude-opus-5-5"
		id := uniq("ct-sesadm-sub")
		c.post("/api/providers", map[string]any{
			"id": id, "name": "CT session claude sub", "type": "claude-subscription", "enabled": true, "models": []string{model},
		}).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true}}
		c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
		return id + ":" + model
	}

	offOCG := os.Getenv("ALMA_NODE_OPENCODE_GO_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
	offSub := os.Getenv("ALMA_NODE_CLAUDE_SUB_ADMISSION") == "1" || os.Getenv("ALMA_NODE_MODEL_ADMISSION") == "1"
	goMode := ctServer() == "go"
	// A claude-subscription session lives in the process that cloaks: with
	// the kill switch the Go turn's and Node's subagent's differ.
	subSplit := goMode && offSub
	var lines []string
	runs, keptWant := 0, 0
	for _, tc := range []struct {
		label, typ, how string
	}{
		{"opencode-go profile", "opencode-go", "profile"},
		{"opencode-go inherited", "opencode-go", "inherited"},
		{"claude-sub inherited", "claude-subscription", "inherited"},
	} {
		runs++
		if tc.how == "inherited" && ((tc.typ == "opencode-go" && offOCG) || (tc.typ == "claude-subscription" && offSub)) {
			keptWant++
		}
		var llm *mockllm.Server
		var model string
		if tc.typ == "opencode-go" {
			llm = ctLLM(t)
			model = b6Provider(t, c, "opencode-go", llm.URL+"/v1/", "kimi-k2", nil)
		} else {
			llm, model = claudeLLM, claudeModel()
		}
		if tc.how == "profile" && offOCG {
			keptWant++
		}
		tag := uniq("ct-sesadm")
		subPrompt := "SUBTASK " + tag
		taskArgs := `{"description":"contract subtask","prompt":"` + subPrompt + `","subagent_type":"general-purpose"`
		if tc.how == "profile" {
			agentID := "ct-ses-profile"
			ctPatchSettingsUndo(t, c, map[string]any{"agents": map[string]any{
				"enabled": true, "subagents": true,
				"profiles": []any{map[string]any{
					"id": agentID, "name": "CT Session Profile", "executionMode": "general-purpose", "enabled": true,
					"prompt": "Contract agent.", "model": model,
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
			t.Fatalf("%s: turn did not complete; types %v", tc.label, evTypes(evs))
		}
		var sub, par []mockllm.Request
		for _, r := range llm.Requests() {
			if isSub(&r) {
				sub = append(sub, r)
			} else if r.Stream && isParent(&r) {
				par = append(par, r)
			}
		}
		if len(par) == 0 {
			t.Fatalf("%s: no parent request", tc.label)
		}
		sess := newSessionNames(tid)
		lines = append(lines, fmt.Sprintf("%s subagent requests=%d parent requests=%d", tc.label, len(sub), len(par)))
		for i := range par {
			lines = append(lines, sessionRequestLines(tc.typ, fmt.Sprintf("%s parent%d", tc.label, i), &par[i], tag, sess)...)
		}
		for i := range sub {
			lines = append(lines, sessionRequestLines(tc.typ, fmt.Sprintf("%s req%d", tc.label, i), &sub[i], tag, sess)...)
		}
		if tc.typ == "claude-subscription" && !subSplit {
			want := par[0].Header.Get("X-Claude-Code-Session-Id")
			for i, r := range append(par, sub...) {
				if got := r.Header.Get("X-Claude-Code-Session-Id"); want == "" || got != want {
					t.Errorf("%s: request %d session %q, want the parent's %q", tc.label, i, got, want)
				}
			}
		}
		parentFollow := false
		for _, r := range par {
			if r.HasToolResult(parentCall) && bytes.Contains(r.Body, []byte(subFinal)) {
				parentFollow = true
			}
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		lines = append(lines, fmt.Sprintf("%s parent result carries subagent text=%v rows=%d", tc.label, parentFollow, len(msgs)))
	}

	// A manual compaction on a thread whose model (the summary model) is each
	// type: getAIModel's object, built with the thread, summarises.
	var compactTIDs []string
	for _, typ := range []string{"opencode-go", "claude-subscription"} {
		var llm *mockllm.Server
		var model string
		if typ == "opencode-go" {
			llm = ctLLM(t)
			model = b6Provider(t, c, "opencode-go", llm.URL+"/v1/", "kimi-k2", nil)
		} else {
			llm, model = claudeLLM, claudeModel()
		}
		b6WindowModel(t, c, model, 200000)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		compactTIDs = append(compactTIDs, tid)
		ws := wsDial(t, "/ws/threads")
		seed := uniq("ct-sesadm-seed")
		isSummary := func(q *mockllm.Request) bool {
			return q.Stream && strings.Contains(q.LastUserText(), "full conversation to compact") && bytes.Contains(q.Body, []byte(seed))
		}
		for i := 0; i < 3; i++ {
			text := fmt.Sprintf("%s-%d hello", seed, i) + c5Pad
			llm.Once(func(q *mockllm.Request) bool {
				return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
			},
				mockllm.Reply{Text: fmt.Sprintf("ct-sesadm-reply-%d", i) + c5Pad})
			evs := turnEvents(t, ws, generate(t, ws, tid, model, text), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("%s seed %d did not complete; types %v", typ, i, evTypes(evs))
			}
		}
		llm.Once(isSummary, mockllm.Reply{Text: "## ct-sesadm-summary"})
		mark := ws.mark()
		ans := c.post("/api/threads/"+esc(tid)+"/compact", map[string]any{}).Want(200).Obj()
		ws.waitFor(mark, 30*time.Second, "context_compacted", func(m map[string]any) bool {
			return m["type"] == "context_compacted" && dig(m, "data", "threadId") == tid
		})
		lines = append(lines, fmt.Sprintf("%s compact answer success=%v compactedCount=%v error=%v", typ, ans["success"], ans["compactedCount"], ans["error"]))
		var sums, seeds []mockllm.Request
		for _, q := range llm.Requests() {
			if isSummary(&q) {
				sums = append(sums, q)
			} else if q.Stream && bytes.Contains(q.Body, []byte(seed)) {
				seeds = append(seeds, q)
			}
		}
		sess := newSessionNames(tid)
		lines = append(lines, fmt.Sprintf("%s compact summary requests=%d", typ, len(sums)))
		for i := range sums {
			lines = append(lines, sessionRequestLines(typ, fmt.Sprintf("%s compact summary req%d", typ, i), &sums[i], "", sess)...)
		}
		if typ == "claude-subscription" && !subSplit && len(seeds) > 0 {
			want := seeds[0].Header.Get("X-Claude-Code-Session-Id")
			for i, q := range sums {
				if got := q.Header.Get("X-Claude-Code-Session-Id"); want == "" || got != want {
					t.Errorf("claude-sub summary %d session %q, want the thread's %q", i, got, want)
				}
			}
		}
	}
	goldenCompare(t, "session-admission.golden.txt", lines)

	if b24HasLog(t) {
		log := b24Log(t)[from:]
		inGo := strings.Count(log, "] runs in Go")
		kept := map[string]bool{}
		for _, m := range regexp.MustCompile(`\[Subagent ([^\]]+)\] runs in Node: provider-type:(opencode-go|claude-subscription)`).FindAllStringSubmatch(log, -1) {
			kept[m[1]] = true
		}
		lent, goCompacts, lentWant := 0, 0, 0
		for i, tid := range compactTIDs {
			lent += strings.Count(log, "[compactcallback] thread "+tid+":")
			goCompacts += strings.Count(log, "[ManualCompact] thread "+tid+": Go compacts")
			if (i == 0 && offOCG) || (i == 1 && offSub) {
				lentWant++
			}
		}
		t.Logf("subagents run in Go: %d, in Node by provider type: %d; Go compactions: %d, summary calls lent to Node: %d", inGo, len(kept), goCompacts, lent)
		if goMode && (inGo != runs-keptWant || len(kept) != keptWant || goCompacts != 2 || lent != lentWant) {
			t.Errorf("go mode: %d subagents ran in Go (want %d), %d kept in Node by provider type (want %d); %d Go compactions (want 2), %d summary calls lent to Node (want %d)",
				inGo, runs-keptWant, len(kept), keptWant, goCompacts, lent, lentWant)
		}
		if !goMode && inGo != 0 {
			t.Errorf("%d subagents ran in Go outside go mode", inGo)
		}
	}
}

// sessionNames names a request's session: "thread" (the thread's id),
// "random#n" (an alma-<uuid> one, numbered by first appearance), else "other".
type sessionNames struct {
	tid  string
	seen map[string]int
}

func newSessionNames(tid string) *sessionNames {
	return &sessionNames{tid: tid, seen: map[string]int{}}
}

var opencodeRandomSession = regexp.MustCompile(`^alma-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func (s *sessionNames) name(v string) string {
	switch {
	case v == "":
		return "none"
	case v == s.tid:
		return "thread"
	case opencodeRandomSession.MatchString(v):
		if _, ok := s.seen[v]; !ok {
			s.seen[v] = len(s.seen) + 1
		}
		return fmt.Sprintf("random#%d", s.seen[v])
	}
	return "other"
}

var sessionMaskUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
var sessionMaskHex = regexp.MustCompile(`[0-9a-f]{32,}`)

// sessionRequestLines: opencode-go's chat request with its session and user
// agent; claude-subscription's cloaked one with machine-dependent ids masked
// (its session is compared with the parent's outside the golden).
func sessionRequestLines(typ, label string, r *mockllm.Request, tag string, sess *sessionNames) []string {
	if tag == "" {
		tag = "\x00"
	}
	out := admissionRequestLines(label, r, tag)
	if typ == "opencode-go" {
		return append(out, fmt.Sprintf("%s session=%s user-agent=%s", label, sess.name(r.Header.Get("X-Opencode-Session")), r.Header.Get("User-Agent")))
	}
	for i, l := range out {
		out[i] = sessionMaskHex.ReplaceAllString(sessionMaskUUID.ReplaceAllString(l, "UUID"), "HEX")
	}
	return append(out, fmt.Sprintf("%s x-app=%s session-header=%v", label, r.Header.Get("X-App"), r.Header.Get("X-Claude-Code-Session-Id") != ""))
}
