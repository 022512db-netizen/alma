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

// B72: the project-card consult and draft, recorded once in node mode and
// shared by every mode. The golden holds each model request the routes send
// (the consultant's system prompt with the saved card, the draft, the
// options and an unresolvable @-pointer; the compaction call over an
// outgrown transcript; the draft's prompt from the consultation) and what
// the routes answer, with the run's ids and folder replaced by names.
func TestCtProjectConsultB72(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	dir := ctTempDir(t)
	w := ctWorkspace(t, c, dir)
	id, wsPath, wsName := str(w["id"]), str(w["path"]), str(w["name"])
	p := "/api/workspaces/" + esc(id)
	th := ctThread(t, c, map[string]any{"workspaceId": id, "title": "B72 golden thread"})
	tid := str(th["id"])

	norm := strings.NewReplacer(wsPath, "<DIR>", dir, "<DIR>", wsName, "<NAME>", id, "<WS>", model, "<MODEL>", tid, "<THREAD>")
	var lines []string
	line := func(s string) { lines = append(lines, norm.Replace(s)) }
	seen := 0
	requests := func(label string) {
		t.Helper()
		reqs := llm.Requests()
		for ; seen < len(reqs); seen++ {
			r := reqs[seen]
			if !r.IsGeneration() {
				continue
			}
			var body struct {
				Messages []struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"messages"`
			}
			if err := json.Unmarshal(r.Body, &body); err != nil {
				t.Fatalf("%s: request body: %v", label, err)
			}
			line("== request (" + label + ")")
			for _, m := range body.Messages {
				var text string
				if json.Unmarshal(m.Content, &text) != nil {
					var parts []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					}
					_ = json.Unmarshal(m.Content, &parts)
					var b []string
					for _, pt := range parts {
						b = append(b, pt.Type+":"+pt.Text)
					}
					text = strings.Join(b, "|")
				}
				line("-- " + m.Role)
				line(text)
			}
		}
	}

	c.put(p+"/project-card", map[string]any{
		"brief":  "B72 brief with @[Pinned](alma://thread/ct-b72-missing)",
		"focus":  "B72 focus",
		"resume": []any{map[string]any{"uri": "alma://thread/ct-b72-gone", "label": "Gone"}},
	}).Want(200)
	c.put(p+"/project-config", map[string]any{
		"defaultModel":        model,
		"preferredSkills":     []any{"b72-skill"},
		"completionTemplates": []any{map[string]any{"name": "PR ready", "condition": "tests pass"}},
	}).Want(200)

	// An outgrown transcript: ten turns of 3000 characters fold the oldest
	// four into a summary before the answer.
	file := filepath.Join(dir, ".alma", "project-card-consult.json")
	var old []any
	for i := 0; i < 9; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		old = append(old, map[string]any{"id": "old" + string(rune('a'+i)), "role": role, "content": strings.Repeat(string(rune('a'+i)), 3000), "at": "2026-01-01T00:00:00.000Z"})
	}
	raw, _ := json.Marshal(map[string]any{"version": 1, "messages": old})
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// The draft's prompt carries the consultation, so its rule goes first.
	llm.On(bodyHas("You draft project cards"), mockllm.Reply{Text: "```json\n{\"brief\":\"B72 drafted brief\",\"focus\":null}\n```"})
	llm.On(bodyHas("You condense a consultation"), mockllm.Reply{Text: "  B72 summary of the early turns  "})
	llm.On(bodyHas("ct-b72-ask"), mockllm.Reply{Text: " B72 answer "})

	ans := c.post(p+"/project-card/consult", map[string]any{
		"question": "  ct-b72-ask what about @[Q](alma://thread/ct-b72-q)?  ",
		"draft": map[string]any{
			"cardDirty": true,
			"card":      map[string]any{"brief": "B72 draft brief", "focus": "B72 focus", "resume": []any{}},
			"config":    map[string]any{"defaultModel": model, "restricted": map[string]any{"tools": []any{"Bash"}}},
		},
		"options": map[string]any{
			"models": []any{map[string]any{"value": model, "label": "Mock", "hint": "the mock model"}},
			"tools":  []any{map[string]any{"value": "Bash"}, map[string]any{"value": "Read", "label": "Read"}},
			"skills": map[string]any{},
		},
	}).Want(200).Obj()
	requests("consult")
	line("answer: " + str(dig(ans, "answer", "role")) + " " + str(dig(ans, "answer", "content")) + " " + str(dig(ans, "answer", "model")))
	msgs, _ := dig(ans, "transcript", "messages").([]any)
	line("transcript: " + itoa(len(msgs)) + " messages; summary " + str(dig(ans, "transcript", "summary", "text")) + " through " + str(dig(ans, "transcript", "summary", "throughId")) + " count " + jsonStr(dig(ans, "transcript", "summary", "count")))
	stored, _ := os.ReadFile(file)
	var onDisk map[string]any
	if err := json.Unmarshal(stored, &onDisk); err != nil || len(onDisk["messages"].([]any)) != 11 || dig(onDisk, "summary", "throughId") != "oldd" {
		t.Fatalf("stored transcript: %v %s", err, stored)
	}
	if !strings.HasPrefix(string(stored), "{\n  \"version\": 1,\n  \"messages\": [\n    {\n      \"at\": \"2026-01-01T00:00:00.000Z\",") {
		t.Fatalf("stored layout:\n%.200s", stored)
	}

	dr := c.post(p+"/project-card/draft", map[string]any{"fromConsult": true}).Want(200).Obj()
	requests("draft")
	pr := dig(dr, "card", "proposal")
	line("proposal: brief " + jsonStr(dig(pr, "brief")) + " focus " + jsonStr(dig(pr, "focus")) + " reason " + str(dig(pr, "reason")) + " source " + str(dig(pr, "source")) + " resume " + jsonStr(dig(pr, "resume")))
	goldenCompare(t, "project-consult-b72.golden.txt", lines)
}
