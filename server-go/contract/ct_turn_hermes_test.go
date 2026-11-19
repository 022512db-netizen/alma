//go:build contract

package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(hermes): a model without function calling gets its tools through
// @ai-sdk-tool/parser's hermesToolMiddleware (server.ts getAIModel): the
// tools go into the system prompt, the model writes <tool_call> JSON in its
// text, the stream parser turns that into tool calls, and the next step
// sends the calls back as <tool_call> text and the results as
// <tool_response> user text. In go mode the turn streams in Go
// (internal/hermes); ALMA_NODE_HERMES=1 keeps it in Node. Every
// mode must send the model the same requests and persist the same parts.
//
// The steps' replies stream in small chunks, so tags split across chunks.
// They cover: reasoning, text around calls, two calls in one step, a string
// argument for an integer field, a call missing a brace, relaxed JSON, an
// end tag inside a string, an array of calls, an unterminated call at the
// finish, an unknown tool, a prototype-sensitive key, and a start tag
// nested in an unclosed call. Recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnHermes sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnHermes sh server-go/scripts/contract.sh go
//	ALMA_NODE_HERMES=1 CT_RUN=TestTurnHermes sh server-go/scripts/contract.sh go
func TestTurnHermes(t *testing.T) {
	c := newClient(t)
	server := b7MCPServer(t, c)
	llm := ctLLM(t)
	model := hermesProvider(t, c, llm.URL+"/v1", "mock-ct-hermes")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	tag := uniq("ct-hermes")
	echo, count := server+"__echo", server+"__b7_count"
	call := func(name, args string) string { return `{"name":"` + name + `","arguments":` + args + `}` }

	steps := []mockllm.Reply{
		{Reasoning: "weighing hermes tools", ChunkSize: 4, Text: "Let me look.\n<tool_call>\n" +
			`{"name": "` + echo + `", "arguments": {"text": "hi hermes"}}` + "\n</tool_call>\n" +
			"<tool_call>" + call(count, `{"n":"7","label":"seven"}`) + "</tool_call>\nBoth sent."},
		{ChunkSize: 3, Text: "Next: <tool_call>" + `{"name": "` + echo + `", "arguments": {"text": "broken"}` + "</tool_call> then " +
			"<tool_call>{name: '" + echo + "', arguments: {text: 'relaxed', }}</tool_call> and " +
			"<tool_call>" + call(echo, `{"text":"tag </tool_call> inside"}`) + "</tool_call> end"},
		{ChunkSize: 5, Text: "<tool_call>[" + call(echo, `{"text":"arr 1"}`) + "," + call(echo, `{"text":"arr 2"}`) + "]</tool_call>\n" +
			"<tool_call>" + call(echo, `{"text":"unterminated"}`)},
		{ChunkSize: 6, Text: "Unknown: <tool_call>" + call("nope_tool", `{}`) + "</tool_call> proto <tool_call>" +
			call(echo, `{"text":"p","__proto__":{"x":1}}`) + "</tool_call> nested <tool_call>" + call(echo, `{"text":"nested a"}`) +
			"\n<tool_call>" + call(echo, `{"text":"nested b"}`) + "</tool_call>"},
	}
	// The step is the number of user messages that carry tool responses.
	step := func(r *mockllm.Request) int {
		n := 0
		msgs, _ := r.JSON["messages"].([]any)
		for _, m := range msgs {
			if dig(m, "role") == "user" && strings.Contains(hermesContent(dig(m, "content")), "<tool_response>") {
				n++
			}
		}
		return n
	}
	mine := func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(string(r.Body), tag)
	}
	for i, reply := range steps {
		i := i
		llm.On(func(r *mockllm.Request) bool { return mine(r) && step(r) == i }, reply)
	}
	llm.On(mine, mockllm.Reply{Text: "hermes done."})

	from := b25LogLen(t)
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{server}, "tools": []string{echo, count},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "use the tools " + tag}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}

	mask := func(s string) string {
		s = strings.ReplaceAll(s, server, "<srv>")
		return strings.ReplaceAll(s, tag, "<tag>")
	}
	var lines []string
	n := 0
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if !mine(&r) {
			continue
		}
		n++
		_, tools := r.JSON["tools"]
		_, choice := r.JSON["tool_choice"]
		lines = append(lines, "request "+itoa(n)+": tools="+map[bool]string{true: "yes", false: "no"}[tools]+
			" tool_choice="+map[bool]string{true: "yes", false: "no"}[choice])
		msgs, _ := r.JSON["messages"].([]any)
		for _, m := range msgs {
			role, _ := dig(m, "role").(string)
			text := hermesContent(dig(m, "content"))
			if role == "system" {
				// Alma's own prompt carries paths and dates; the part the
				// middleware adds starts with its template.
				i := strings.Index(text, "You are a function calling AI model.")
				if i < 0 {
					t.Fatalf("request %d: no Hermes system prompt: %.2000s", n, text)
				}
				lines = append(lines, "  system (hermes part, after Alma's prompt + "+
					jsonQ(text[len(strings.TrimRight(text[:i], "\n")):i])+"):")
				lines = append(lines, hermesPromptLines(mask(text[i:]))...)
				continue
			}
			if role == "user" && strings.HasPrefix(text, "[Context:") {
				// The first user message carries dates and Alma's context
				// blocks; the user's own text is its last line.
				lines = append(lines, "  user (context, then): "+jsonQ(mask(text[strings.LastIndex(text, "\n")+1:])))
				continue
			}
			mb, _ := json.Marshal(m)
			if strings.Contains(string(mb), `"tool_calls"`) || role == "tool" {
				t.Errorf("request %d sends native tool calls: %s", n, mb)
			}
			lines = append(lines, "  "+role+": "+jsonQ(mask(text)))
		}
	}
	if n < 2 {
		t.Fatalf("%d generation requests", n)
	}

	msgs := c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr()
	ids := map[string]string{}
	for _, msg := range msgs {
		if dig(msg, "message", "role") != "assistant" {
			continue
		}
		ps, _ := dig(msg, "message", "parts").([]any)
		lines = append(lines, "persisted assistant: "+itoa(len(ps))+" parts")
		for _, p := range ps {
			m, _ := p.(map[string]any)
			keep := map[string]any{}
			for _, k := range []string{"type", "text", "toolName", "state", "input", "output", "errorText"} {
				if v, ok := m[k]; ok {
					keep[k] = v
				}
			}
			if id, _ := m["toolCallId"].(string); id != "" {
				if _, ok := ids[id]; !ok {
					ids[id] = "call#" + itoa(len(ids)+1)
				}
				keep["toolCallId"] = ids[id]
			}
			lines = append(lines, "  "+mask(jsonNoEsc(keep)))
		}
	}
	goldenCompare(t, "turn-hermes.golden.txt", lines)

	// The turn streams in Go in go mode, unless ALMA_NODE_HERMES=1.
	if b24HasLog(t) {
		inGo := b24Turns() && os.Getenv("ALMA_NODE_HERMES") != "1"
		re := regexp.MustCompile(`\[GoTurn\] thread ` + regexp.QuoteMeta(tid) + `: turn \S+ streams in Go`)
		if inGo {
			eventually(t, 15*time.Second, "Go streaming", func() bool { return re.MatchString(b24Log(t)[from:]) })
		} else if re.MatchString(b24Log(t)[from:]) {
			t.Errorf("mode %s (ALMA_NODE_HERMES=%q): the turn streamed in Go", ctServer(), os.Getenv("ALMA_NODE_HERMES"))
		}
	}
}

// hermesProvider is a custom openai-chat provider whose one model has
// function calling switched off, so its tool turns go through Hermes.
func hermesProvider(t *testing.T, c *ctClient, baseURL, model string) string {
	t.Helper()
	id := uniq("ct-hermes-p")
	c.post("/api/providers", map[string]any{
		"id": id, "name": "CT Hermes", "type": "custom", "apiFormat": "openai-chat", "apiKey": "ct-key",
		"baseURL": baseURL, "enabled": true, "models": []string{model},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
	entry := map[string]any{"id": model, "capabilityOverrides": map[string]any{"functionCalling": false}}
	c.put("/api/providers/"+esc(id)+"/models", map[string]any{"models": []string{model}, "availableModels": []any{entry}}).Want(200)
	return id + ":" + model
}

// hermesContent is a chat message's content as text: a string as is, an
// array of parts as its text parts in order (a non-text part as its type).
func hermesContent(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, p := range x {
			if b.Len() > 0 {
				b.WriteString("⁣")
			}
			if s, ok := dig(p, "text").(string); ok && dig(p, "type") == "text" {
				b.WriteString(s)
			} else {
				ty, _ := dig(p, "type").(string)
				b.WriteString("[" + ty + "]")
			}
		}
		return b.String()
	}
	return ""
}

// hermesPromptLines is the Hermes system prompt as golden lines: the
// template around the tool list as is, the MCP fixture's tools in full, and
// each other tool (Alma's built-ins, whose long descriptions change with
// main) as its name, size and hash, so every byte still counts.
func hermesPromptLines(s string) []string {
	const open, close = "<tools> ", " </tools>"
	i, j := strings.Index(s, open), strings.LastIndex(s, close)
	if i < 0 || j < i {
		return []string{"    " + jsonQ(s)}
	}
	out := []string{"    " + jsonQ(s[:i+len(open)])}
	for _, line := range strings.Split(s[i+len(open):j], "\n{\"type\": \"function\"") {
		if !strings.HasPrefix(line, "{\"type\": \"function\"") {
			line = "{\"type\": \"function\"" + line
		}
		if strings.Contains(line, `"name": "<srv>__`) {
			out = append(out, "      "+jsonQ(line))
			continue
		}
		name := line
		if k := strings.Index(line, `"name": "`); k >= 0 {
			name = line[k+9:]
			name = name[:strings.Index(name, `"`)]
		}
		sum := sha256.Sum256([]byte(line))
		out = append(out, "      tool "+name+": "+itoa(len(line))+" bytes, sha256 "+hex.EncodeToString(sum[:8]))
	}
	return append(out, "    "+jsonQ(s[j:]))
}

func jsonQ(s string) string { return jsonNoEsc(s) }

// jsonNoEsc is v's JSON without HTML escaping (tags stay readable).
func jsonNoEsc(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}
