//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtG2PresentationValidate: PresentationValidate in a turn. What the
// model sees and the persisted tool part are the golden (recorded in node
// mode). In go mode the Go turn reads the deck's state and validates it
// itself (internal/presentations/validate.go); a missing deck, a state the
// schema rejects, an input that is not a UUID and an SVG JS and Go case-fold
// differently go back to Node.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtG2PresentationValidate sh scripts/contract.sh node
//	CT_RUN=TestCtG2PresentationValidate sh scripts/contract.sh go
func TestCtG2PresentationValidate(t *testing.T) {
	c := newClient(t)
	root := mcTempRoot(t)
	ws := mcWorkspace(t, c, root)
	wsRoot := str(ws["path"])
	if wsRoot == "" {
		wsRoot = root
	}
	one := "[" + pmSlide("s1", "["+pmText+"]") + "]"
	// Every issue code, the defaults zod fills in, and JS's \s and \r?\n.
	issues := "[" + strings.Join([]string{
		`{"id":"a","role":"hero","layoutKey":"statement-center","backgroundGradient":{"stops":[{"position":0.5,"color":"000000"},{"position":0.5,"color":"ffffff"}]},"elements":[` +
			`{"type":"text","id":"Big-Title","x":9.5,"y":0,"w":1,"h":1,"text":"a\r\nb\rc\n\nd","fontSize":20,"animations":[{"effect":"fade"},{"effect":"fade"}]},` +
			`{"type":"text","id":"body","x":0,"y":0,"w":1,"h":1,"runs":[{"text":" "},{"text":"\u3000\ufeff"}],"fontSize":12.5,"allowOverlap":true},` +
			`{"type":"code","id":"c","x":0,"y":2,"w":1,"h":1,"code":"x","animations":[{"effect":"fade"},{"effect":"wipe"}]},` +
			`{"type":"svg","id":"s","x":0.5,"y":2.5,"w":1,"h":1,"svg":"<svg onload\u00a0=x>","altText":"a","animations":[{"effect":"fade"}]},` +
			`{"type":"chart","id":"ch","x":3,"y":3,"w":1,"h":1,"chartType":"bar","categories":["a","b"],"series":[{"name":"S","values":[1],"pointColors":["ff0000",null]}]},` +
			`{"type":"table","id":"tb","x":3.5,"y":3.5,"w":1,"h":1,"rows":[["a","b"],["c"]],"columnWidths":[1],"rowHeights":[1,1,1],"highlightRows":[0,2]},` +
			`{"type":"shape","id":"sh","x":0,"y":0,"w":5,"h":5,"shape":"rect"},` +
			`{"type":"text","id":"body","x":0,"y":5,"w":3,"h":0.4,"text":"` + strings.Repeat("word ", 30) + `","fontSize":30},` +
			`{"type":"svg","id":"s2","x":6,"y":0,"w":1,"h":1,"svg":"<svg><style>@IMPORT url(x)</style><a xlink:HREF = 'JavaScript:x'/></svg>","altText":"b"},` +
			`{"type":"svg","id":"s3","x":6,"y":2,"w":1,"h":1,"svg":"<svg style=\"fill:url( 'file:x')\"/>","altText":"c"},` +
			`{"type":"svg","id":"s4","x":6,"y":4,"w":1,"h":1,"svg":"<svg><foreignObjectX/><scripts/></svg>","altText":"d"},` +
			`{"type":"table","id":"tb2","x":8,"y":0,"w":1,"h":1,"rows":[[]]}` +
			`]}`,
		pmSlide("a", `[{"type":"text","id":"subtitle","x":0,"y":0,"w":2,"h":1,"text":"ok","fontSize":24}]`),
		pmSlide("b", `[{"type":"text","id":"x","x":0,"y":0,"w":2,"h":1,"text":"ok"}]`),
		`{"id":"c","layoutKey":"metric-spotlight","elements":[{"type":"text","id":"y","x":0,"y":0,"w":2,"h":1,"text":"ok"}]}`,
	}, ",") + "]"
	decks := map[string]string{
		"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a61": pmDeck("rich", "ROOT/out/deck.pptx", "2026-01-02T00:00:00.000Z", pmRich, `"layout":"standard"`),
		"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a62": pmDeck("issues", "ROOT", "2026-01-02T00:00:00.000Z", issues, `"layout":"standard"`,
			`"design":{"visualDirection":"v","imageDirection":"i","minimumBodyFontSize":18.5}`),
		// Upper case on disk too: a case-sensitive file system (Linux) finds it the same way.
		"0B5F8A3C-2D4E-4F60-9A7B-1C2D3E4F5A63": pmDeck("one", "ROOT/deck.pptx", "2026-01-02T00:00:00.000Z", one),
		"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a64": pmDeck("empty", "ROOT/../elsewhere/deck.pptx", "2026-01-02T00:00:00.000Z", "[]"),
		"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a65": pmDeck("bad", "ROOT/deck.pptx", "2026-01-02T00:00:00.000Z", one, `"version":2`),
		"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a66": pmDeck("kelvin", "ROOT/deck.pptx", "2026-01-02T00:00:00.000Z",
			"["+pmSlide("s", `[{"type":"svg","id":"v","x":0,"y":0,"w":1,"h":1,"svg":"<svg on\u212aey=x/>","altText":"k"}]`)+"]"),
	}
	for id, body := range decks {
		dir := filepath.Join(wsRoot, ".alma", "presentations", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "presentation.json"), []byte(strings.ReplaceAll(body, "ROOT", wsRoot)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(ws["id"])})["id"])
	wsc := wsDial(t, "/ws/threads")

	var calls []mockllm.ToolCall
	for _, a := range []struct{ id, args string }{
		{"rich", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a61"}`},
		{"issues", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a62","extra":1}`},
		{"one", `{"presentation_id":"0B5F8A3C-2D4E-4F60-9A7B-1C2D3E4F5A63"}`},
		{"empty", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a64"}`},
		{"bad", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a65"}`},
		{"kelvin", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a66"}`},
		{"missing", `{"presentation_id":"0b5f8a3c-2d4e-4f60-9a7b-1c2d3e4f5a69"}`},
		{"notuuid", `{"presentation_id":"deck-1"}`},
	} {
		calls = append(calls, mockllm.ToolCall{ID: "call_pv_" + a.id, Name: "PresentationValidate", Args: a.args})
	}
	last := calls[len(calls)-1].ID
	load := []mockllm.ToolCall{{ID: "call_pvload", Name: "PresentationValidate", Args: `{}`}}
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(last) }, mockllm.Reply{Text: "validated"})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && r.HasToolResult("call_pvload") && !r.HasToolResult(last)
	}, mockllm.Reply{ToolCalls: calls})
	llm.Once(func(r *mockllm.Request) bool {
		return r.Stream && strings.Contains(r.LastUserText(), "ct-g2-validate") && !r.HasToolResult("call_pvload")
	}, mockllm.Reply{ToolCalls: load})
	evs := turnEvents(t, wsc, generate(t, wsc, tid, model, "ct-g2-validate go"), tid)

	norm := func(s string) string { return strings.ReplaceAll(s, wsRoot, "<root>") }
	results := map[string]string{}
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if !r.Stream || !r.HasToolResult(last) {
			continue
		}
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatal(err)
		}
		for _, m := range body.Messages {
			if id, _ := m["tool_call_id"].(string); strings.HasPrefix(id, "call_pv") {
				b, _ := json.Marshal(m["content"])
				results[id] = string(b)
			}
		}
	}
	if len(results) == 0 {
		t.Fatalf("no follow-up request with the tool results; types %v", evTypes(evs))
	}
	parts := map[string]string{}
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		ps, _ := dig(m, "message", "parts").([]any)
		for _, p := range ps {
			if id := str(dig(p, "toolCallId")); strings.HasPrefix(id, "call_pv") {
				b, _ := json.Marshal(map[string]any{"type": dig(p, "type"), "state": dig(p, "state"), "input": dig(p, "input"), "errorText": dig(p, "errorText"), "output": dig(p, "output")})
				parts[id] = string(b)
			}
		}
	}
	var lines []string
	for _, call := range append(load, calls...) {
		if results[call.ID] == "" || parts[call.ID] == "" {
			t.Errorf("%s: no result", call.ID)
		}
		lines = append(lines, call.ID+" model: "+norm(results[call.ID]), call.ID+" part: "+norm(parts[call.ID]))
	}
	goldenCompare(t, "g2-presentation-validate.golden.txt", lines)
}
