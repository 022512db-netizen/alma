//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
	"github.com/yetone/alma/server-go/internal/turntools"
)

// go-bridge(turntools): a Go-driven turn's built-in tool definitions come
// from Go's catalog (turntools.Builtin; prepare sends {name, builtin}) in go
// mode, from Node's toolSchemas in node mode and with
// ALMA_NODE_TURN_TOOLS_BUILTIN=1. Each leg asks for every built-in tool
// (generate_response's tools) and reduces the first generation request's
// tool declarations, in order, to name + the sha256 of the declaration's
// canonical JSON (keys sorted; every name, description and schema value
// exact). Legs: anthropic, custom openai-chat, and custom openai-chat with
// hashline Edit on. The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnToolsBuiltin sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnToolsBuiltin sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_TOOLS_BUILTIN=1 CT_RUN=TestTurnToolsBuiltin sh server-go/scripts/contract.sh go
func TestTurnToolsBuiltin(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	keys := turntools.BuiltinNames()
	var lines []string
	for _, leg := range []struct {
		label, typ, path, model string
		extra                   map[string]any
		kind                    mockllm.Kind
		hashline                bool
	}{
		{"anthropic", "anthropic", "/v1", "mock-claude-ct-tools", nil, mockllm.KindAnthropic, false},
		{"custom chat", "custom", "/v1", "mock-ct-tools", map[string]any{"apiFormat": "openai-chat"}, mockllm.KindChat, false},
		{"custom chat hashline", "custom", "/v1", "mock-ct-tools-hl", map[string]any{"apiFormat": "openai-chat"}, mockllm.KindChat, true},
	} {
		if leg.hashline {
			ctPatchSettingsUndo(t, c, map[string]any{"tools": map[string]any{"hashlineEdit": true}})
			t.Cleanup(func() { c.put("/api/settings", map[string]any{"tools": map[string]any{"hashlineEdit": false}}) })
		}
		model := b6Provider(t, c, leg.typ, llm.URL+leg.path, leg.model, leg.extra)
		tag := uniq("ct-ttb")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": keys,
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "tools " + tag}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", leg.label, evTypes(evs))
		}
		var req *mockllm.Request
		for _, r := range llm.RequestsOf(leg.kind) {
			if r.IsGeneration() && strings.Contains(r.LastUserText(), tag) {
				req = &r
				break
			}
		}
		if req == nil {
			t.Fatalf("%s: no %s generation request", leg.label, leg.kind)
		}
		var body struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatalf("%s: request body: %v", leg.label, err)
		}
		if len(body.Tools) < 20 {
			t.Fatalf("%s: only %d tools offered", leg.label, len(body.Tools))
		}
		lines = append(lines, leg.label+": "+itoa(len(body.Tools))+" tools")
		for _, raw := range body.Tools {
			var v map[string]any
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatalf("%s: tool %s: %v", leg.label, raw, err)
			}
			name, _ := v["name"].(string)
			if fn, ok := v["function"].(map[string]any); ok {
				name, _ = fn["name"].(string)
			}
			lines = append(lines, "  "+name+" "+canonicalDigest(t, v))
		}
	}
	goldenCompare(t, "turn-tools-builtin.golden.txt", lines)
}

// canonicalDigest is the sha256 (first 16 hex digits) of v's JSON with
// sorted keys and no HTML escaping.
func canonicalDigest(t *testing.T, v any) string {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])[:16]
}
