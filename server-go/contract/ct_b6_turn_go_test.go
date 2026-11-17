//go:build contract

package contract

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B6: turns of the provider types the Go-turn allow-list admits in B6
// (server.ts goTurnSdkTypes). Each runs the same in node and go modes.

const b6Reminder = "<system-reminder>You should use tool calls to answer the question. If the task is complete, use the AttemptCompletion tool to present your result.</system-reminder>"

// b6Provider creates a provider of type typ with baseURL and one enabled
// model (tool use on), and returns "providerId:modelId".
func b6Provider(t *testing.T, c *ctClient, typ, baseURL, model string, extra map[string]any) string {
	t.Helper()
	id := uniq("ct-b6-" + typ)
	body := map[string]any{
		"id": id, "name": "CT B6 " + typ, "type": typ, "apiKey": "ct-key", "baseURL": baseURL,
		"enabled": true, "models": []string{model},
	}
	for k, v := range extra {
		body[k] = v
	}
	if typ == "google" {
		// With no embedding model set, memory embeds with the first google
		// provider and ignores its baseURL (server.ts getEmbeddingProvider):
		// every turn's memory lookup would reach Google's API. Point memory
		// at a closed loopback port instead while this provider exists.
		dead := uniq("ct-b6-embed-dead")
		c.post("/api/providers", map[string]any{
			"id": dead, "name": "CT dead embed", "type": "custom", "apiKey": "ct-key", "apiFormat": "openai-chat",
			"baseURL": ctLoopbackURL(ctClosedPort(t)) + "/v1", "enabled": true, "models": []string{"mock-dead"},
		}).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(dead)) })
		ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"embeddingModel": dead + ":mock-dead"}})
	}
	c.post("/api/providers", body).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true}}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
	return id + ":" + model
}

// The OpenAI-compatible types (createOpenAICompatible / createDeepSeek /
// createOpenRouter) run a tool turn through /chat/completions with the
// provider's key as a Bearer token.
func TestB6ChatProviderTypes(t *testing.T) {
	c := newClient(t)
	for _, typ := range []string{"moonshot", "volcengine", "zai-coding-plan", "ollama", "deepseek", "openrouter"} {
		t.Run(typ, func(t *testing.T) {
			llm := ctLLM(t)
			model := b6Provider(t, c, typ, llm.URL+"/v1", "mock-"+typ, nil)
			first, second, follow := b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b6-"+typ)
			for i, r := range []mockllm.Request{first, second, follow} {
				if r.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer ct-key" || r.Model != "mock-"+typ {
					t.Fatalf("request %d: %s model=%s headers=%v", i, r.Path, r.Model, r.Header)
				}
			}
		})
	}
}

// kimi-coding-plan is createAnthropic with the beta header; a Cloudflare AI
// Gateway URL picks Anthropic, Google or OpenAI Responses by its path.
func TestB6GatewayProviderTypes(t *testing.T) {
	c := newClient(t)
	t.Run("kimi-coding-plan", func(t *testing.T) {
		llm := ctLLM(t)
		model := b6Provider(t, c, "kimi-coding-plan", llm.URL+"/v1", "mock-kimi", nil)
		first, second, _ := b5ToolTurn(t, c, llm, model, mockllm.KindAnthropic, "ct-b6-kimi")
		for _, r := range []mockllm.Request{first, second} {
			if r.Path != "/v1/messages" || r.Header.Get("x-api-key") != "ct-key" || r.Header.Get("anthropic-beta") == "" {
				t.Fatalf("request %s headers=%v", r.Path, r.Header)
			}
		}
	})
	t.Run("cloudflare anthropic", func(t *testing.T) {
		llm := ctLLM(t)
		model := b6Provider(t, c, "cloudflare-ai-gateway", llm.URL+"/v1/acct/gw/anthropic", "mock-cf-ant", nil)
		first, _, _ := b5ToolTurn(t, c, llm, model, mockllm.KindAnthropic, "ct-b6-cfant")
		if first.Path != "/v1/acct/gw/anthropic/messages" || first.Header.Get("x-api-key") != "ct-key" {
			t.Fatalf("request %s headers=%v", first.Path, first.Header)
		}
	})
	t.Run("cloudflare openai", func(t *testing.T) {
		llm := ctLLM(t)
		model := b6Provider(t, c, "cloudflare-ai-gateway", llm.URL+"/v1/acct/gw/openai", "mock-cf-oai", nil)
		first, second, follow := b5ToolTurnRaw(t, c, llm, model, mockllm.KindResponses, "ct-b6-cfoai")
		if first.Path != "/v1/acct/gw/openai/responses" || first.Header.Get("Authorization") != "Bearer ct-key" {
			t.Fatalf("request %s headers=%v", first.Path, first.Header)
		}
		// createOpenAI without Alma's store:false (that is the 'openai' type
		// only): the SDK's default store, so the replay is item references.
		for i, r := range []mockllm.Request{first, second, follow} {
			if _, ok := r.JSON["store"]; ok {
				t.Fatalf("request %d sends store=%v", i, r.JSON["store"])
			}
		}
		items, _ := follow.JSON["input"].([]any)
		var refs, calls int
		for _, it := range items {
			switch dig(it, "type") {
			case "item_reference":
				refs++
			case "function_call", "function_call_output":
				if dig(it, "call_id") == "call_ct_b6_cfoai" {
					calls++
				}
			}
		}
		if refs != 1 || calls != 2 {
			in, _ := json.Marshal(items)
			t.Fatalf("follow-up replay: %d item references, %d call items: %.3000s", refs, calls, in)
		}
	})
	t.Run("cloudflare google", func(t *testing.T) {
		llm := ctLLM(t)
		model := b6Provider(t, c, "cloudflare-ai-gateway", llm.URL+"/v1/acct/gw/google-ai-studio/v1beta", "mock-cf-goo", nil)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		llm.On(tfStream("ct-b6-cfgoo"), mockllm.Reply{Text: "cf google answer"})
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b6-cfgoo hi"), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("turn did not complete; types %v", evTypes(evs))
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindGoogle) {
			if r.Stream && strings.Contains(r.LastUserText(), "ct-b6-cfgoo") {
				req = &r
			}
		}
		if req == nil || req.Path != "/v1/acct/gw/google-ai-studio/v1beta/models/mock-cf-goo:streamGenerateContent" || req.Header.Get("x-goog-api-key") != "ct-key" {
			t.Fatalf("google request %+v", req)
		}
		msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
		if len(msgs) != 2 || assistantText(msgs[1]) != "cf google answer" {
			t.Fatalf("persisted %v", msgs)
		}
	})
}

// googleReminders counts the AttemptCompletion reminders in a Google request.
func googleReminders(r mockllm.Request) (n int) {
	cs, _ := r.JSON["contents"].([]any)
	for _, c := range cs {
		parts, _ := dig(c, "parts").([]any)
		for _, p := range parts {
			if dig(p, "text") == b6Reminder {
				n++
			}
		}
	}
	return n
}

// A Gemini text model gets AttemptCompletion: after a tool step prepareStep
// appends the reminder; a stream that stops without output after calling a
// tool is retried in the same bubble with the reminder; AttemptCompletion
// ends the turn.
func TestB6GeminiAttemptCompletion(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b6Provider(t, c, "google", llm.URL+"/v1beta", "gemini-ct", nil)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	isReminder := func(r *mockllm.Request) bool { return r.Stream && r.LastUserText() == b6Reminder }
	llm.Once(tfStream("ct-b6-gem-one"), mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{Name: "Bash", Args: `{"command":"echo ct-b6-gem-ok","description":"contract test"}`}},
	})
	llm.Once(isReminder, mockllm.Reply{}) // stops with nothing: the retry
	llm.Once(isReminder, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{Name: "AttemptCompletion", Args: `{"result":"ct-b6-gem done"}`}},
	})
	llm.On(isReminder, mockllm.Reply{Text: "unexpected extra request"})

	ws := wsDial(t, "/ws/threads")
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b6-gem-one"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("gemini turn did not complete; types %v", evTypes(evs))
	}
	var reqs []mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindGoogle) {
		if r.Stream {
			reqs = append(reqs, r)
		}
	}
	if len(reqs) != 3 {
		t.Fatalf("%d streamed requests, want 3", len(reqs))
	}
	tools := func(r mockllm.Request) (names []string) {
		decls, _ := dig(r.JSON, "tools").([]any)
		for _, d := range decls {
			fs, _ := dig(d, "functionDeclarations").([]any)
			for _, f := range fs {
				names = append(names, str(dig(f, "name")))
			}
		}
		return names
	}
	if !strings.Contains(strings.Join(tools(reqs[0]), ","), "AttemptCompletion") {
		t.Fatalf("AttemptCompletion not offered: %v", tools(reqs[0]))
	}
	// Request 1: the prompt alone. 2: the prepareStep reminder after the
	// tool step. 3: the retry — the step's response plus one reminder (the
	// prepareStep reminder was never part of the history).
	for i, want := range []int{0, 1, 1} {
		if got := googleReminders(reqs[i]); got != want {
			t.Fatalf("request %d carries %d reminders, want %d: %.1500s", i, got, want, reqs[i].Body)
		}
	}
	// user, model (Bash call), user (functionResponse), user (reminder) —
	// the empty step's response adds no content.
	n2, _ := reqs[1].JSON["contents"].([]any)
	n3, _ := reqs[2].JSON["contents"].([]any)
	if len(n2) != 4 || len(n3) != 4 {
		t.Fatalf("contents: %d, %d; want 4, 4", len(n2), len(n3))
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	if len(msgs) != 2 {
		t.Fatalf("persisted %d messages, want user + one assistant bubble: %v", len(msgs), msgs)
	}
	var types []string
	parts, _ := dig(msgs[1], "message", "parts").([]any)
	for _, p := range parts {
		if typ := str(dig(p, "type")); strings.HasPrefix(typ, "tool-") {
			types = append(types, typ+":"+str(dig(p, "state")))
		}
	}
	if strings.Join(types, ",") != "tool-Bash:output-available,tool-AttemptCompletion:output-available" {
		t.Fatalf("assistant tool parts %v", types)
	}
}

// b6WindowModel re-enables the provider's model with a context window.
func b6WindowModel(t *testing.T, c *ctClient, modelRef string, window int) {
	t.Helper()
	id, model, _ := strings.Cut(modelRef, ":")
	entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": true, "contextWindow": window}}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
}

// Mid-turn compaction (b3:near-compaction): a tool step whose reported
// input tokens pass the auto-compact threshold makes prepareStep summarise
// the oldest turns before the next step; the compaction is persisted (rows
// marked, an indicator added) by Node in both modes.
func TestB6MidTurnCompaction(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-cmp", nil)
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	for i := 0; i < 5; i++ {
		evs := turnEvents(t, ws, generate(t, ws, tid, model, fmt.Sprintf("ct-b6-cmp-seed-%d hello", i)), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}

	isSummary := func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "full conversation to compact")
	}
	llm.On(isSummary, mockllm.Reply{Text: "ct-b6-cmp-summary"})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_b6_cmp") },
		mockllm.Reply{Text: "ct-b6-cmp done"})
	llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "ct-b6-cmp-go") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{{ID: "call_ct_b6_cmp", Name: "Bash", Args: `{"command":"echo ct-b6-cmp-ok","description":"contract test"}`}},
		Usage:     &mockllm.Usage{Input: 190000, Output: 20},
	})

	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b6-cmp-go"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	started := indexOf(evs, 0, isType("context_compaction_started"))
	done := indexOf(evs, 0, isType("context_compacted"))
	if started < 0 || done < started || dig(evs[started], "data", "duringMultiTurn") != true ||
		dig(evs[done], "data", "success") != true || dig(evs[done], "data", "duringMultiTurn") != true {
		t.Fatalf("compaction events; types %v", evTypes(evs))
	}
	if dig(evs[done], "data", "compactedMessageCount") != 4.0 {
		t.Fatalf("compacted %v, want the two oldest turns", dig(evs[done], "data", "compactedMessageCount"))
	}

	var summary, follow *mockllm.Request
	for _, r := range llm.Requests() {
		r := r
		switch {
		case isSummary(&r):
			summary = &r
		case r.Stream && r.HasToolResult("call_ct_b6_cmp"):
			follow = &r
		}
	}
	if summary == nil || follow == nil {
		t.Fatalf("summary %v follow-up %v", summary != nil, follow != nil)
	}
	// The summariser sees the two oldest turns; the next step is sent the
	// summary, the four kept turns and this turn's tool step.
	sum := string(summary.Body)
	if !strings.Contains(sum, "ct-b6-cmp-seed-0") || !strings.Contains(sum, "ct-b6-cmp-seed-1") || strings.Contains(sum, "ct-b6-cmp-seed-2") {
		t.Fatalf("summary request: %.2000s", sum)
	}
	fb := string(follow.Body)
	if !strings.Contains(fb, "ct-b6-cmp-summary") || strings.Contains(fb, "ct-b6-cmp-seed-0") || strings.Contains(fb, "ct-b6-cmp-seed-1") ||
		!strings.Contains(fb, "ct-b6-cmp-seed-2") || !strings.Contains(fb, "ct-b6-cmp-ok") {
		t.Fatalf("follow-up request: %.3000s", fb)
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	var compacted, indicators int
	for _, m := range msgs {
		if dig(m, "metadata", "isCompacted") == true {
			compacted++
		}
		if dig(m, "metadata", "isCompactionIndicator") == true {
			indicators++
			if !strings.Contains(str(dig(m, "metadata", "compactionSummary")), "ct-b6-cmp-summary") {
				t.Fatalf("indicator %v", m)
			}
		}
	}
	if compacted != 4 || indicators != 1 || !strings.Contains(assistantText(msgs[len(msgs)-2])+assistantText(msgs[len(msgs)-1]), "ct-b6-cmp done") {
		t.Fatalf("persisted: %d compacted, %d indicators, %d rows", compacted, indicators, len(msgs))
	}
}

// go-bridge(turns): Go answers a step's `none` itself once Node has seen
// the turn's tool set (the local compaction gate); the step whose usage
// nears the window still reaches Node and compacts.
func TestB6MidTurnCompactionLocalGate(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-gate", nil)
	b6WindowModel(t, c, model, 200000)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	for i := 0; i < 5; i++ {
		evs := turnEvents(t, ws, generate(t, ws, tid, model, fmt.Sprintf("ct-b6-gate-seed-%d hello", i)), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("seed %d did not complete; types %v", i, evTypes(evs))
		}
	}
	isSummary := func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "full conversation to compact")
	}
	bash := func(id, echo string) mockllm.ToolCall {
		return mockllm.ToolCall{ID: id, Name: "Bash", Args: `{"command":"echo ` + echo + `","description":"contract test"}`}
	}
	llm.On(isSummary, mockllm.Reply{Text: "ct-b6-gate-summary"})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_gate_3") }, mockllm.Reply{Text: "ct-b6-gate done"})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_gate_2") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{bash("call_ct_gate_3", "ct-gate-3")}, Usage: &mockllm.Usage{Input: 190000, Output: 20}})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult("call_ct_gate_1") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{bash("call_ct_gate_2", "ct-gate-2")}, Usage: &mockllm.Usage{Input: 1200, Output: 20}})
	llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), "ct-b6-gate-go") }, mockllm.Reply{
		ToolCalls: []mockllm.ToolCall{bash("call_ct_gate_1", "ct-gate-1")}, Usage: &mockllm.Usage{Input: 1000, Output: 20}})

	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b6-gate-go"), tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
	n := 0
	for i := indexOf(evs, 0, isType("context_compaction_started")); i >= 0; i = indexOf(evs, i+1, isType("context_compaction_started")) {
		n++
	}
	if n != 1 {
		t.Fatalf("%d compactions; types %v", n, evTypes(evs))
	}
	done := indexOf(evs, 0, isType("context_compacted"))
	if done < 0 || dig(evs[done], "data", "success") != true || dig(evs[done], "data", "compactedMessageCount") != 4.0 {
		t.Fatalf("compaction %v", evs[done])
	}
	var follow *mockllm.Request
	steps := 0
	for _, r := range llm.Requests() {
		r := r
		if r.Stream && !isSummary(&r) && (strings.Contains(r.LastUserText(), "ct-b6-gate-go") || r.HasToolResult("call_ct_gate_1")) {
			steps++
		}
		if r.Stream && r.HasToolResult("call_ct_gate_3") {
			follow = &r
		}
	}
	// Only the step after the near-window usage carries the summary.
	if follow == nil || !strings.Contains(string(follow.Body), "ct-b6-gate-summary") || strings.Contains(string(follow.Body), "ct-b6-gate-seed-0") || steps != 4 {
		t.Fatalf("follow-up %v, %d steps", follow != nil, steps)
	}
	for _, r := range llm.Requests() {
		r := r
		if r.Stream && r.HasToolResult("call_ct_gate_2") && !r.HasToolResult("call_ct_gate_3") && strings.Contains(string(r.Body), "ct-b6-gate-summary") {
			t.Fatal("compacted before the window filled")
		}
	}
}

// Provider-native context management (b3:native-context): official
// Anthropic and OpenAI endpoints get the context_management request field
// and no client-side summariser.
func TestB6NativeContextManagement(t *testing.T) {
	c := newClient(t)
	for _, tc := range []struct {
		typ, base, model string
		kind             mockllm.Kind
		want             string
	}{
		{"anthropic", "/api.anthropic.com/v1", "claude-opus-4-6", mockllm.KindAnthropic, `"compact_20260112"`},
		{"openai", "/api.openai.com/v1", "gpt-5.2", mockllm.KindResponses, `"compaction"`},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			llm := ctLLM(t)
			model := b6Provider(t, c, tc.typ, llm.URL+tc.base, tc.model, nil)
			b6WindowModel(t, c, model, 200000)
			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			tag := "ct-b6-native-" + tc.typ
			llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "native answer"})
			ws := wsDial(t, "/ws/threads")
			evs := turnEvents(t, ws, generate(t, ws, tid, model, tag), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("turn did not complete; types %v", evTypes(evs))
			}
			var req *mockllm.Request
			for _, r := range llm.RequestsOf(tc.kind) {
				if r.Stream && strings.Contains(r.LastUserText(), tag) {
					req = &r
				}
			}
			if req == nil {
				t.Fatal("no streamed request")
			}
			cm, ok := req.JSON["context_management"]
			if b, _ := json.Marshal(cm); !ok || !strings.Contains(string(b), tc.want) {
				t.Fatalf("context_management %s in %.1500s", b, req.Body)
			}
			msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
			if len(msgs) != 2 || assistantText(msgs[1]) != "native answer" {
				t.Fatalf("persisted %v", msgs)
			}
		})
	}
}

// b6Docx is a minimal DOCX whose one paragraph is text.
func b6Docx(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`},
	} {
		w, err := z.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f[1]))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A PDF and a DOCX in the first user message reach the model the same way
// in node and go modes, in that turn and replayed from history in the next:
// the DOCX as Node's extracted text, the PDF as the provider's own document
// part on a PDF-capable type (anthropic, google, openai) and as Node's
// saved-for-tools note elsewhere.
func TestB6PdfDocxContent(t *testing.T) {
	c := newClient(t)
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	pdf64 := base64.StdEncoding.EncodeToString(pdf)
	docx64 := base64.StdEncoding.EncodeToString(b6Docx(t, "ct-b6 docx body"))
	for _, tc := range []struct {
		typ, base, model string
		kind             mockllm.Kind
		pdfWant          string
	}{
		{"anthropic", "/v1", "mock-claude", mockllm.KindAnthropic, `"source":{"type":"base64","media_type":"application/pdf","data":"` + pdf64 + `"}`},
		{"google", "/v1beta", "gemini-ct-pdf", mockllm.KindGoogle, `"inlineData":{"mimeType":"application/pdf","data":"` + pdf64 + `"}`},
		{"openai", "/v1", "mock-gpt", mockllm.KindResponses, `"file_data":"data:application/pdf;base64,` + pdf64 + `"`},
		{"moonshot", "/v1", "mock-moon-pdf", mockllm.KindChat, `[Attachment \"notes.pdf\" (application/pdf, `},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			llm := ctLLM(t)
			model := b6Provider(t, c, tc.typ, llm.URL+tc.base, tc.model, nil)
			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			tag := "ct-b6-pdf-" + tc.typ
			llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "read it"})
			ws := wsDial(t, "/ws/threads")
			mark := tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "enabledMCPServerIds": []any{},
				"userMessage": map[string]any{"role": "user", "parts": []any{
					map[string]any{"type": "file", "mediaType": "application/pdf", "filename": "notes.pdf", "url": "data:application/pdf;base64," + pdf64},
					map[string]any{"type": "file", "mediaType": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "filename": "notes.docx", "url": "data:application/vnd.openxmlformats-officedocument.wordprocessingml.document;base64," + docx64},
					map[string]any{"type": "text", "text": tag + "-one summarize"},
				}}})
			if evs := turnEvents(t, ws, mark, tid); indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("turn did not complete; types %v", evTypes(evs))
			}
			if evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-two again"), tid); indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("second turn did not complete; types %v", evTypes(evs))
			}
			var reqs []mockllm.Request
			for _, r := range llm.RequestsOf(tc.kind) {
				if r.Stream && strings.Contains(r.LastUserText(), tag) {
					reqs = append(reqs, r)
				}
			}
			if len(reqs) != 2 {
				t.Fatalf("%d streamed requests, want 2", len(reqs))
			}
			for i, r := range reqs {
				body := string(r.Body)
				// CT_B6_DUMP=<dir> keeps the bodies, to diff a node run with a go run.
				if dir := os.Getenv("CT_B6_DUMP"); dir != "" {
					_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.json", tc.typ, i)), r.Body, 0o644)
				}
				if strings.Count(body, tc.pdfWant) != 1 || strings.Count(body, `[File: notes.docx]\nct-b6 docx body`) != 1 || strings.Contains(body, docx64) {
					t.Fatalf("request %d: %.4000s", i, body)
				}
			}
		})
	}
}
