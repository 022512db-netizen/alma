//go:build contract

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnhummingbird): a QuickChat turn's Hummingbird context (Go's
// turns/hummingbird.go in go mode, renderHummingbirdContext and the
// guidance string in node mode). Each leg sends one QuickChat turn with a
// pre-warmed context; the golden is the user message's text part (the
// rendered snippet before the typed text) and the system prompt's
// <hummingbird_context_guidance> section. The last legs are a context the JS
// throws on (no snippet either way) and a turn not from QuickChat.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnHummingbird sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnHummingbird sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_HUMMINGBIRD=1 CT_RUN=TestTurnHummingbird sh server-go/scripts/contract.sh go
func TestTurnHummingbird(t *testing.T) {
	// Both Go modes run Node with the bridge (it is not tied to a Go-driven turn).
	mode := os.Getenv("ALMA_CT_SERVER")
	inGo := (mode == "go" || mode == "go-proxy") && os.Getenv("ALMA_NODE_TURN_HUMMINGBIRD") != "1"
	rendered := func() int { return strings.Count(b24Log(t), "[turnhummingbird] rendered the QuickChat context in Go") }
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "anthropic", nil, nil)
	sel := "pick <this> & " + strings.Repeat("é", 1600)
	var lines []string
	var firstGuidance string
	for _, leg := range []struct {
		label     string
		quick     bool
		ctx       map[string]any
		rendersGo bool
	}{
		{"full", true, map[string]any{
			"frontApp": map[string]any{
				"pid": 42, "appName": "Safari & Co", "bundleId": "com.apple.Safari", "appPath": "/Applications/Safari.app",
				"windowTitle": `Docs "x" <y>`, "url": "https://example.test/?a=1&b=2",
				"focusedElement": map[string]any{"value": nil, "textSelection": sel}, "permissionDenied": false, "durationMs": 3,
			},
			"traversal": map[string]any{"pid": 42, "windowTitle": "Docs", "content": "line one\n<b>bold</b> & more", "truncated": false, "source": "ax", "durationMs": 9},
		}, true},
		{"traversal-only", true, map[string]any{
			"frontApp":  map[string]any{"appName": "", "focusedElement": map[string]any{"textSelection": " \n\t"}},
			"traversal": map[string]any{"content": "only the tree"},
		}, true},
		{"url-only", true, map[string]any{"frontApp": map[string]any{"url": "https://u.test/p", "focusedElement": nil}, "traversal": nil}, true},
		{"nothing", true, map[string]any{"frontApp": map[string]any{"bundleId": ""}, "traversal": map[string]any{"content": ""}}, true},
		{"throws", true, map[string]any{"frontApp": map[string]any{"appName": 42}, "traversal": map[string]any{"content": "kept?"}}, false},
		{"not-quickchat", false, nil, false},
	} {
		tag := uniq("ct-thb")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		data := map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "what is this " + tag}}},
		}
		if leg.quick {
			data["fromQuickChat"] = true
			data["hummingbirdContext"] = leg.ctx
		}
		before := rendered()
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": data})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: did not complete; types %v", leg.label, evTypes(evs))
		}
		if got := rendered() - before; inGo && leg.rendersGo && got == 0 {
			t.Fatalf("%s: Go did not render the context (no [turnhummingbird] line)", leg.label)
		} else if (!inGo || !leg.rendersGo) && got != 0 {
			t.Fatalf("%s: Go rendered the context", leg.label)
		}
		var req *mockllm.Request
		reqs := llm.RequestsOf(mockllm.KindAnthropic)
		for i := range reqs {
			r := &reqs[i]
			if r.IsGeneration() && strings.Contains(r.LastUserText(), tag) && r.JSON["system"] != nil {
				if req == nil || len(fmt.Sprint(r.JSON["system"])) > len(fmt.Sprint(req.JSON["system"])) {
					req = r
				}
			}
		}
		if req == nil {
			t.Fatalf("%s: no anthropic request", leg.label)
		}
		var system strings.Builder
		switch sys := req.JSON["system"].(type) {
		case string:
			system.WriteString(sys)
		case []any:
			for _, b := range sys {
				if s, ok := dig(b, "text").(string); ok {
					system.WriteString(s)
				}
			}
		}
		guidance := "none"
		if i := strings.Index(system.String(), "<hummingbird_context_guidance>"); i >= 0 {
			j := strings.Index(system.String(), "</hummingbird_context_guidance>")
			guidance = string(mustJSON(system.String()[i-2 : j+len("</hummingbird_context_guidance>")]))
		}
		// The snippet: the user message's first text part is the dynamic
		// context block, then the snippet, then the sent-at header (the
		// typed text is a part of its own). The fixtures' snippets have no "]\n\n".
		msgs, _ := req.JSON["messages"].([]any)
		first, _ := dig(msgs[len(msgs)-1], "content", 0, "text").(string)
		k := strings.LastIndex(first, "\n\n[Message sent-at: ")
		if !strings.HasPrefix(first, "[Context: ") || k < 0 {
			t.Fatalf("%s: first part is not context + sent-at: %q", leg.label, first)
		}
		head := first[:k+2]
		snippet := head[strings.LastIndex(head, "]\n\n")+3:]
		var texts []string
		content, _ := dig(msgs[len(msgs)-1], "content").([]any)
		for _, p := range content[1:] {
			if s, ok := dig(p, "text").(string); ok {
				texts = append(texts, strings.ReplaceAll(s, tag, "<tag>"))
			}
		}
		user := fmt.Sprintf("snippet=%s parts=%s", mustJSON(snippet), mustJSON(texts))
		if leg.label != "full" && guidance != "none" {
			if guidance != firstGuidance {
				t.Fatalf("%s: guidance differs from the first leg's", leg.label)
			}
			guidance = "same"
		}
		if leg.label == "full" {
			firstGuidance = guidance
		}
		lines = append(lines, fmt.Sprintf("%s user=%s guidance=%s", leg.label, user, guidance))
	}
	goldenCompare(t, "turn-hummingbird.golden.txt", lines)
}
