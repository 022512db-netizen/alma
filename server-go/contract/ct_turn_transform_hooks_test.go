//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Postmortem 485 (Discord: xinmm): chat.system.transform and
// chat.params.transform were declared, documented and offered in Settings →
// Hooks, and no turn ever called them. What a plugin or a hooks.json rule
// answers must be in the request the model gets, whichever side streams it.

// thLine is a plugin that appends one line to the system prompt.
func thLine(line string) string {
	return `export async function activate(context) {
  const s = context.events.on('chat.system.transform', async (input, output) => {
    output.systemPrompt = input.systemPrompt + '\n\n` + line + ` ' + (typeof input.threadId) + ' ' + input.model;
  });
  return { dispose() { s.dispose(); } };
}
`
}

// thParams is a plugin that answers params, an object literal's text.
func thParams(params string) string {
	return `export async function activate(context) {
  const s = context.events.on('chat.params.transform', async (input, output) => { output.params = ` + params + `; });
  return { dispose() { s.dispose(); } };
}
`
}

func TestCtTurnTransformHooks(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "custom", nil, nil)
	mcToolModel(t, c, model)
	bare := model[strings.LastIndex(model, ":")+1:]
	ws := wsDial(t, "/ws/threads")

	// turn sends one message and returns the request the model got.
	turn := func(t *testing.T) (string, map[string]any) {
		t.Helper()
		tag := letterTag()
		llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "ok " + tag})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		mark := tfSend(ws, "generate_response", map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{}, "userMessage": tfUser(tag + " hello"),
		})
		if evs := turnEvents(t, ws, mark, tid); indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("the turn did not complete: %v", evTypes(evs))
		}
		var got []mockllm.Request
		for _, r := range llm.RequestsOf(mockllm.KindChat) {
			if r.Stream && strings.Contains(r.LastUserText(), tag) {
				got = append(got, r)
			}
		}
		if len(got) != 1 {
			t.Fatalf("%d requests for the turn, want 1", len(got))
		}
		ms, _ := got[0].JSON["messages"].([]any)
		if len(ms) == 0 || dig(ms[0], "role") != "system" {
			t.Fatalf("the request has no system message first: %d messages", len(ms))
		}
		return jsonStr(dig(ms[0], "content")), got[0].JSON
	}
	limit := func(body map[string]any) any {
		if v, ok := body["max_tokens"]; ok {
			return v
		}
		return body["max_completion_tokens"]
	}

	plainSystem, plain := turn(t)
	if _, ok := plain["temperature"]; ok {
		t.Fatalf("a turn without plugins sends a temperature: %v", plain["temperature"])
	}

	t.Run("two plugins each append to the system prompt", func(t *testing.T) {
		ctInstallPlugin(t, c, ctPluginID("ct-th-a"), nil, thLine("FIRST-LINE"))
		ctInstallPlugin(t, c, ctPluginID("ct-th-b"), nil, thLine("SECOND-LINE"))
		system, body := turn(t)
		for _, want := range []string{"FIRST-LINE string " + bare, "SECOND-LINE string " + bare} {
			if strings.Count(system, want) != 1 {
				t.Errorf("%q is in the system prompt %d times, want once", want, strings.Count(system, want))
			}
		}
		if len(system) < len(plainSystem) {
			t.Errorf("the system prompt lost text: %d chars, %d without the plugins", len(system), len(plainSystem))
		}
		if limit(body) != limit(plain) {
			t.Errorf("the output limit changed: %v, was %v", limit(body), limit(plain))
		}
	})

	t.Run("an output limit", func(t *testing.T) {
		ctInstallPlugin(t, c, ctPluginID("ct-th-c"), nil, thParams("{ maxTokens: 777 }"))
		system, body := turn(t)
		if limit(body) != 777.0 {
			t.Errorf("the output limit is %v, want 777", limit(body))
		}
		if strings.Contains(system, "FIRST-LINE") {
			t.Error("a removed plugin still rewrites the system prompt")
		}
	})

	t.Run("sampling parameters", func(t *testing.T) {
		ctInstallPlugin(t, c, ctPluginID("ct-th-d"), nil, thParams("{ ...input.params, temperature: 0.25, topP: 0.5 }"))
		_, body := turn(t)
		if body["temperature"] != 0.25 || body["top_p"] != 0.5 {
			t.Errorf("temperature %v and top_p %v, want 0.25 and 0.5", body["temperature"], body["top_p"])
		}
		if limit(body) != limit(plain) {
			t.Errorf("the output limit changed: %v, was %v", limit(body), limit(plain))
		}
	})

	t.Run("a handler that throws or answers nonsense changes nothing", func(t *testing.T) {
		ctInstallPlugin(t, c, ctPluginID("ct-th-e"), nil, `export async function activate(context) {
  const a = context.events.on('chat.system.transform', async (input, output) => { output.systemPrompt = 42; throw new Error('th boom'); });
  const b = context.events.on('chat.params.transform', async (input, output) => { output.params = { temperature: 'hot', maxTokens: -1 }; });
  return { dispose() { a.dispose(); b.dispose(); } };
}
`)
		system, body := turn(t)
		if _, ok := body["temperature"]; ok || limit(body) != limit(plain) {
			t.Errorf("temperature %v, output limit %v (was %v)", body["temperature"], limit(body), limit(plain))
		}
		if len(system) < len(plainSystem)/2 {
			t.Errorf("the system prompt is %d chars, %d without the plugin", len(system), len(plainSystem))
		}
	})

	t.Run("hooks.json rules", func(t *testing.T) {
		ctHooksRestore(t, c)
		rule := func(out string) []any {
			return []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "echo '" + out + "'"}}}}
		}
		c.put("/api/hooks", map[string]any{"config": map[string]any{"hooks": map[string]any{
			"chat.system.transform": rule(`{"updatedInput":{"systemPrompt":"ONLY THIS PROMPT"}}`),
			"chat.params.transform": rule(`{"updatedInput":{"params":{"maxTokens":555}}}`),
		}}}).Want(200)
		system, body := turn(t)
		if !strings.Contains(system, "ONLY THIS PROMPT") || len(system) > len(plainSystem)/2 {
			t.Errorf("the rule's prompt was not taken: %d chars (%d without it), has it %v", len(system), len(plainSystem), strings.Contains(system, "ONLY THIS PROMPT"))
		}
		if limit(body) != 555.0 {
			t.Errorf("the output limit is %v, want 555", limit(body))
		}
	})
}
