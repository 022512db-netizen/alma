//go:build contract

package contract

import (
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
	"github.com/yetone/alma/server-go/internal/subagentprompt"
)

// ctSystemText is the system message of a chat-completions request.
func ctSystemText(r *mockllm.Request) string {
	msgs, _ := r.JSON["messages"].([]any)
	for _, m := range msgs {
		mm, _ := m.(map[string]any)
		if mm["role"] != "system" {
			continue
		}
		switch c := mm["content"].(type) {
		case string:
			return c
		case []any:
			var sb strings.Builder
			for _, p := range c {
				pm, _ := p.(map[string]any)
				s, _ := pm["text"].(string)
				sb.WriteString(s)
			}
			return sb.String()
		}
	}
	return ""
}

// go-bridge(subagent prompt): the system prompt a Task subagent's model
// receives is the same whether Node builds it (node mode, or
// ALMA_NODE_SUBAGENT_PROMPT=1) or the Go subagent run does: the type's
// prompt, the <environment> note of its local workspace, the managed agent
// profile and catalog, and <available_skills> for a skill-capable type.
func TestCtSubagentSystemPrompt(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	wsp := ctWorkspace(t, c, dir)
	ctSkillsCleanup(t, c)
	skill := uniq("ct-subprompt-skill")
	ctWriteSkill(t, ctPersonalSkillsPath(t, c), skill, ctSkillMD(skill, "Subagent prompt skill", "", "\n# Body\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")

	const skillsNote = "\n\nWhen you need extended capabilities (web search, web fetch, etc.), use the Skill tool to invoke the appropriate skill from <available_skills>. Follow skill instructions exactly."
	for _, tc := range []struct {
		name, typ, args string
		want            []string
		skills          bool
	}{
		{name: "general-purpose", typ: "general-purpose", args: `"subagent_type":"general-purpose"`, skills: true,
			want: []string{"\n\n<managed_agent_catalog>\nManaged specialist agents available in Alma:\n- designer: Designer\n"}},
		{name: "managed agent", typ: "coder", args: `"agent_id":"developer"`, skills: true,
			want: []string{
				"\n\n<managed_agent_profile>\nYou are operating as Alma's managed specialist agent \"Developer\" (id: developer).\n",
				"\n</managed_agent_profile>\n\nWhen delegating to another managed specialist, call the Task tool with agent_id instead of only relying on a generic subagent_type.\n\n<managed_agent_catalog>\n",
				"\n- developer: Developer (this is you)\n  mode: coder\n",
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tag := uniq("ct-subprompt")
			subPrompt := "SUBTASK " + tag
			parentCall := "call_parent_subprompt"
			llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), subPrompt) }, mockllm.Reply{Text: "SUBRESULT " + tag})
			llm.On(func(r *mockllm.Request) bool {
				return r.Stream && r.HasToolResult(parentCall) && strings.Contains(string(r.Body), tag)
			}, mockllm.Reply{Text: "parent done " + tag})
			llm.Once(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag+"-go") }, mockllm.Reply{
				ToolCalls: []mockllm.ToolCall{{ID: parentCall, Name: "Task", Args: `{"description":"contract subtask","prompt":"` + subPrompt + `",` + tc.args + `,"model":"` + model + `"}`}},
			})
			tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"])})["id"])
			ws := wsDial(t, "/ws/threads")
			evs := turnEvents(t, ws, generate(t, ws, tid, model, tag+"-go"), tid)
			if indexOf(evs, 0, isType("generation_completed")) < 0 {
				t.Fatalf("turn did not complete; types %v", evTypes(evs))
			}
			var sys string
			for _, r := range llm.RequestsOf(mockllm.KindChat) {
				if r.Stream && strings.Contains(r.LastUserText(), subPrompt) {
					r := r
					sys = ctSystemText(&r)
				}
			}
			if sys == "" {
				t.Fatalf("no subagent request with a system prompt")
			}
			t.Logf("subagent system prompt (%d bytes):\n%s", len(sys), sys)
			base, _ := subagentprompt.TypePrompt(tc.typ)
			if base == "" || !strings.HasPrefix(sys, base+"\n\n<environment>\nWorking directory: ") {
				t.Errorf("does not start with the %s prompt and the environment note", tc.typ)
			}
			env := sys[len(base):]
			// agentExecutor's note: macOS on darwin, Linux elsewhere (off Windows).
			platform := "\nPlatform: Linux.\n"
			if runtime.GOOS == "darwin" {
				platform = "\nPlatform: macOS.\n"
			}
			if i := strings.Index(env, "</environment>"); i < 0 || !strings.Contains(env[:i], platform) ||
				!strings.Contains(env[:i], strings.TrimPrefix(dir, "/private")) {
				t.Errorf("environment note: %q", env[:min(len(env), 300)])
			}
			for _, w := range tc.want {
				if !strings.Contains(sys, w) {
					t.Errorf("missing %q", w)
				}
			}
			if tc.skills {
				if !strings.Contains(sys, "\n\n<available_skills>\n") || !strings.Contains(sys, "- \""+skill+"\": Subagent prompt skill") ||
					!strings.HasSuffix(sys, "\n</available_skills>"+skillsNote) {
					t.Errorf("skills block missing or not last")
				}
			}
		})
	}
}
