//go:build contract

package contract

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

var toolModelShape = obj{"model": "string|null", "isAutoDetected": "bool"}

func TestCtToolModelGet(t *testing.T) {
	c := newClient(t)
	// route: GET /api/tool-model
	assertShape(t, "tool-model", c.get("/api/tool-model").Want(200).Obj(), toolModelShape)
	// route: GET /api/tool-model/memory
	assertShape(t, "tool-model/memory", c.get("/api/tool-model/memory").Want(200).Obj(), toolModelShape)

	// A configured tool model wins over auto-detection; the memory tool
	// model falls back to it.
	m := uniq("ct-prov") + ":ct-tool"
	t.Cleanup(func() { c.put("/api/settings", map[string]any{"toolModel": map[string]any{"model": ""}}) })
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": m}})
	assertShape(t, "configured", c.get("/api/tool-model").Want(200).Obj(), obj{"model": m, "isAutoDetected": false})
	mem := c.get("/api/tool-model/memory").Want(200).Obj()
	if mem["model"] != m {
		// Only when no memory-specific tool model is configured.
		if s := c.get("/api/settings").Want(200).Obj(); dig(s, "memory", "toolModel") == nil || dig(s, "memory", "toolModel") == "" {
			t.Fatalf("memory fallback: %v", mem)
		}
	}

	mm := uniq("ct-prov") + ":ct-mem"
	t.Cleanup(func() { c.put("/api/settings", map[string]any{"memory": map[string]any{"toolModel": ""}}) })
	ctPatchSettings(t, c, map[string]any{"memory": map[string]any{"toolModel": mm}})
	assertShape(t, "memory configured", c.get("/api/tool-model/memory").Want(200).Obj(), obj{"model": mm, "isAutoDetected": false})
	assertShape(t, "general unchanged", c.get("/api/tool-model").Want(200).Obj(), obj{"model": m, "isAutoDetected": false})
}

func TestCtToolModelTestValidation(t *testing.T) {
	c := newClient(t)
	// route: POST /api/tool-model/test
	if r := c.post("/api/tool-model/test", map[string]any{"model": "no-colon"}).Want(400).Obj(); r["error"] != "Invalid tool model format" {
		t.Fatalf("bad format: %v", r)
	}
	if r := c.post("/api/tool-model/test", map[string]any{"model": uniq("ct-missing") + ":m"}).Want(400).Obj(); r["error"] != "Tool model provider not found, disabled, or not authenticated" {
		t.Fatalf("unknown provider: %v", r)
	}
	// The configured tool model is used when the body names none.
	t.Cleanup(func() { c.put("/api/settings", map[string]any{"toolModel": map[string]any{"model": ""}}) })
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": "no-colon-either"}})
	if r := c.post("/api/tool-model/test", map[string]any{}).Want(400).Obj(); r["error"] != "Invalid tool model format" {
		t.Fatalf("configured bad model: %v", r)
	}
}

var toolModelTestShape = obj{
	"success": "bool", "selectedTools": arr{"string"}, "testMessage": "string", "expectedTool": "Bash or Glob",
	"metrics": obj{"totalTimeMs": "number"}, "model": "string",
}

func TestCtToolModelTestRun(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	probe := mockllm.MatchUserText("~/Downloads")

	// The model picks Bash: success.
	llm.On(probe, mockllm.Reply{Text: `{"tools":["Bash"],"reasoning":"count folders"}`})
	// route: POST /api/tool-model/test
	r := c.post("/api/tool-model/test", map[string]any{"model": model}).Want(200).Obj()
	assertShape(t, "test ok", r, toolModelTestShape)
	if r["success"] != true || r["model"] != model || r["reasoning"] != "count folders" {
		t.Fatalf("test ok: %v", r)
	}
	if sel, _ := r["selectedTools"].([]any); len(sel) == 0 || findStr(sel, "Bash") < 0 {
		t.Fatalf("selectedTools: %v", r["selectedTools"])
	}
	if len(llm.RequestsOf(mockllm.KindChat)) == 0 {
		t.Fatalf("the probe never reached the model")
	}

	// A wrong pick: 200 (only analyzable tool names survive parsing, so the
	// wrong pick is another built-in, not e.g. WebSearch) with success:false and the verdict.
	llm.Reset()
	llm.On(probe, mockllm.Reply{Text: `{"tools":["Skill"],"reasoning":"look it up"}`})
	r = c.post("/api/tool-model/test", map[string]any{"model": model}).Want(200).Obj()
	assertShape(t, "test wrong", r, toolModelTestShape)
	if r["success"] != false || str(r["error"]) != `Model failed to identify "Bash or Glob" tool for test message. Selected tools: Skill` {
		t.Fatalf("test wrong: %v", r)
	}

	// An unparseable answer reports the parse failure, not a verdict.
	llm.Reset()
	llm.On(probe, mockllm.Reply{Text: "I would use the shell."})
	r = c.post("/api/tool-model/test", map[string]any{"model": model}).Want(200).Obj()
	if r["success"] != false || r["reasoning"] != "Failed to parse response" || len(str(r["error"])) == 0 {
		t.Fatalf("test unparseable: %v", r)
	}
}

func findStr(a []any, s string) int {
	for i, v := range a {
		if v == s {
			return i
		}
	}
	return -1
}
