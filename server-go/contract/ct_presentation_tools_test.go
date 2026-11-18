//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtPresentationTools: PresentationListDesigns, PresentationListLayouts
// and PresentationListIcons give the model the same results whichever runs
// them — Node (node mode) or the Go turn (go mode, native_presentation.go).
// The expected outputs are the ones electron/tools/presentationCatalog.go.test.ts
// recorded from the real tools. A query JS lowercases into ASCII (İ) and an
// input the schema rejects go back to Node in go mode.
func TestCtPresentationTools(t *testing.T) {
	raw, err := os.ReadFile("../internal/turns/presentation_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []struct {
			Tool   string          `json:"tool"`
			Input  json.RawMessage `json:"input"`
			Output json.RawMessage `json:"output"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(ctWorkspace(t, c, t.TempDir())["id"])})["id"])
	ws := wsDial(t, "/ws/threads")

	var calls []mockllm.ToolCall
	want := map[string]string{}
	for _, i := range []int{3, 9, 13, 16, 20, 26} {
		cs := fx.Cases[i]
		id := fmt.Sprintf("call_pres_%d", i)
		calls = append(calls, mockllm.ToolCall{ID: id, Name: cs.Tool, Args: string(cs.Input)})
		out, err := jsjson.Normalize(cs.Output)
		if err != nil {
			t.Fatal(err)
		}
		want[id] = string(out)
	}
	calls = append(calls,
		mockllm.ToolCall{ID: "call_pres_dotted_i", Name: "PresentationListIcons", Args: `{"query":"İ","limit":3}`},
		mockllm.ToolCall{ID: "call_pres_bad_limit", Name: "PresentationListDesigns", Args: `{"limit":9}`},
	)
	last := calls[len(calls)-1].ID
	var load []mockllm.ToolCall
	for _, n := range []string{"PresentationListDesigns", "PresentationListLayouts", "PresentationListIcons"} {
		load = append(load, mockllm.ToolCall{ID: "call_pres_load_" + n, Name: n, Args: `{}`})
	}
	loaded := load[len(load)-1].ID
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(last) }, mockllm.Reply{Text: "presentation tools done"})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult(loaded) && !r.HasToolResult(last)
	}, mockllm.Reply{ToolCalls: calls})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "ct-presentation-tools") && !r.HasToolResult(loaded)
	}, mockllm.Reply{ToolCalls: load})
	evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-presentation-tools go"), tid)

	var follow *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if r.Stream && r.HasToolResult(last) {
			r := r
			follow = &r
		}
	}
	if follow == nil {
		t.Fatalf("no follow-up request with the tool results; types %v", evTypes(evs))
	}
	results := map[string]string{}
	var body any
	if err := json.Unmarshal(follow.Body, &body); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if id, ok := x["tool_call_id"].(string); ok {
				switch cv := x["content"].(type) {
				case string:
					results[id] = cv
				default:
					b, _ := json.Marshal(cv)
					results[id] = string(b)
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

	// İ lowercases to "i̇" in JS: the token "i" (the combining dot splits).
	want["call_pres_dotted_i"] = `{"icons":[{"name":"ice-cream-bowl","keywords":["ice","cream","bowl"]},` +
		`{"name":"ice-cream-cone","keywords":["ice","cream","cone"]},{"name":"id-card","keywords":["id","card"]}]}`
	want["call_pres_bad_limit"] = "*limit*"
	for _, call := range calls {
		got, ok := results[call.ID]
		if !ok {
			t.Errorf("%s: no tool result in the follow-up request", call.ID)
			continue
		}
		t.Logf("%s => %.300q", call.ID, got)
		if w := want[call.ID]; !ctWildMatch(w, got) {
			t.Errorf("%s:\n got %.800q\nwant %.800q", call.ID, got, w)
		}
	}
}
