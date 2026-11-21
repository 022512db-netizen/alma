//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestTurnSkillAllow: a chat that chose its skills loads only the turn's own
// through Skill (turnSkillAllow, Node c537ba699) — a picked list; cleared,
// the turn has no skill at all, always-inject ones included (e1f71c3ee), so
// no Skill tool either; auto selection loads any enabled skill. Node's skill.ts answers in node mode, the Go
// turn's native Skill (native_skill.go) in go mode. The golden is recorded
// in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnSkillAllow sh server-go/scripts/contract.sh node
func TestTurnSkillAllow(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	mcToolModel(t, c, model)
	tag := uniq("ct-tsa")
	root := ctPersonalSkillsPath(t, c)
	pick, always, other := uniq("ct-tsa-pick"), uniq("ct-tsa-always"), uniq("ct-tsa-other")
	pickID := ctSkillID(ctWriteSkill(t, root, pick, ctSkillMD(pick, "Picked "+tag, "", "\n# Pick body\n")))
	ctWriteSkill(t, root, always, ctSkillMD(always, "Always "+tag, "always-inject: true\n", "\n# Always body\n"))
	ctWriteSkill(t, root, other, ctSkillMD(other, "Other "+tag, "", "\n# Other body\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	norm := strings.NewReplacer(root, "ROOT", pick, "PICK", always, "ALWAYS", other, "OTHER", pickID, "PICK_ID", tag, "TAG").Replace

	llm.On(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte(tag))
	}, mockllm.Reply{Text: `{"skillIds":[],"reasoning":"none"}`})

	var lines []string
	leg := func(label string, skillIds any, names ...string) {
		t.Helper()
		th := ctThread(t, c, map[string]any{"model": model})
		tid := str(th["id"])
		c.put("/api/threads/"+esc(tid), map[string]any{"skillIds": skillIds}).Want(200)
		got, _ := json.Marshal(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["skillIds"])
		want, _ := json.Marshal(skillIds)
		if string(got) != string(want) {
			t.Fatalf("%s: thread skillIds %s, want %s", label, got, want)
		}
		text := tag + " " + label
		var calls []mockllm.ToolCall
		for i, n := range names {
			calls = append(calls, mockllm.ToolCall{ID: "call_tsa_" + strings.ReplaceAll(label, " ", "_") + "_" + itoa(i), Name: "Skill", Args: `{"skill":"` + n + `"}`})
		}
		last := calls[len(calls)-1].ID
		llm.On(func(r *mockllm.Request) bool { return r.Stream && r.HasToolResult(last) }, mockllm.Reply{Text: "done " + label})
		llm.Once(func(r *mockllm.Request) bool {
			return r.Stream && r.IsGeneration() && strings.Contains(r.LastUserText(), text) && !r.HasToolResult(last)
		}, mockllm.Reply{ToolCalls: calls})
		ws := wsDial(t, "/ws/threads")
		mark := ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": []string{"Skill"},
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
		}})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: turn did not complete; types %v", label, evTypes(evs))
		}
		results := tsaResults(llm, last)
		lines = append(lines, label+":")
		for _, call := range calls {
			r, ok := results[call.ID]
			if !ok {
				t.Fatalf("%s: no tool result for %s; have %v", label, call.ID, results)
			}
			lines = append(lines, "  "+norm(call.Args)+" => "+norm(r))
		}
	}

	// A picked list: the pick and the always-inject skill load, another
	// enabled skill does not.
	leg("picked", []any{pickID}, other, pick, always)
	// Cleared: no skill, not even the always-inject one, so no Skill tool.
	leg("cleared", []any{}, other, always)
	// Auto selection: any enabled skill.
	leg("auto", "__auto_skill__", other)

	goldenCompare(t, "turn-skill-allow.golden.txt", lines)
}

// tsaResults are the tool results (by call id) of the request that carries callID's.
func tsaResults(llm *mockllm.Server, callID string) map[string]string {
	out := map[string]string{}
	for _, q := range llm.RequestsOf(mockllm.KindChat) {
		if !q.Stream || !q.HasToolResult(callID) {
			continue
		}
		var body any
		_ = json.Unmarshal(q.Body, &body)
		var walk func(v any)
		walk = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if id, ok := x["tool_call_id"].(string); ok {
					if s, ok := x["content"].(string); ok {
						out[id] = s
					} else {
						b, _ := json.Marshal(x["content"])
						out[id] = string(b)
					}
				}
				keys := make([]string, 0, len(x))
				for k := range x {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					walk(x[k])
				}
			case []any:
				for _, e := range x {
					walk(e)
				}
			}
		}
		walk(body)
	}
	return out
}
