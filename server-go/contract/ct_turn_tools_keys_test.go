//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turntools) parts 2 and 3: which tools a Go-driven turn offers
// and in what order. Part 2 (op "keys", ALMA_NODE_TURN_TOOLS_KEYS=1 keeps it
// in Node) decides the turn's tool keys and the active set: the thread's
// earlier autoSelectedTools, the analysis picks with MCP server expansion,
// the artifact tools, tools ToolSearch found in earlier steps, the skills'
// allowed tools, headless. Part 3 (op "catalog",
// ALMA_NODE_TURN_TOOLS_CATALOG=1) decides the catalog's names and order:
// built-ins (hashline Edit), MCP tools, plugin tools, run_script, the
// subagents switch and the project boundary. The model sees the active set
// in catalog order, so each leg reduces the first generation request to its
// tool names, in order (Edit's declaration also by digest). The golden is
// recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestTurnToolsKeys|TestTurnToolsCatalog' sh server-go/scripts/contract.sh node
//	CT_RUN='TestTurnToolsKeys|TestTurnToolsCatalog' sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_TOOLS_KEYS=1 ALMA_NODE_TURN_TOOLS_CATALOG=1 CT_RUN=... sh server-go/scripts/contract.sh go
func TestTurnToolsKeys(t *testing.T) {
	c := newClient(t)
	ctSkillsCleanup(t, c)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-ct-ttk", map[string]any{"apiFormat": "openai-chat"})
	mcToolModel(t, c, model)
	srv := b7MCPServer(t, c)
	tag := uniq("ct-ttk")
	llm.On(func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("skill selection assistant")) && bytes.Contains(r.Body, []byte(tag))
	}, mockllm.Reply{Text: `{"skillIds":[],"reasoning":"none"}`})
	analysis := func(leg, reply string) {
		llm.On(func(r *mockllm.Request) bool {
			return bytes.Contains(r.Body, []byte("tool selection assistant")) && bytes.Contains(r.Body, []byte(tag+" "+leg))
		}, mockllm.Reply{Text: reply})
	}
	norm := func(s string) string { return strings.ReplaceAll(s, srv, "SRV") }
	var lines []string

	// History picks (an analyzable key, a non-analyzable one, one MCP tool
	// of an enabled server), this turn's analysis, artifact mode and a tool
	// an earlier ToolSearch found.
	analysis("history", `{"tools":["Grep","Bash"],"reasoning":"r"}`)
	tid := ttImportThread(t, c, model, map[string]any{}, 1, []any{"PresentationCreate", "WebFetch", srv + "__echo", "nosuch__x"}, "WebSearch")
	lines = append(lines, ttTurn(t, c, llm, "history", tid, model, tag+" history", []string{"__auto__"}, []string{srv}, norm)...)

	// The analysis names one MCP tool: every tool of that server joins.
	analysis("mcp", `{"tools":["Glob","`+srv+`__b7_count"],"reasoning":"r"}`)
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	lines = append(lines, ttTurn(t, c, llm, "mcp pick", tid, model, tag+" mcp", []string{"__auto__"}, []string{srv}, norm)...)

	// Analysis fails (no JSON): the earlier picks stay.
	analysis("broken", `not json`)
	tid = ttImportThread(t, c, model, map[string]any{}, 0, []any{"Read", "Grep"}, "")
	lines = append(lines, ttTurn(t, c, llm, "broken analysis", tid, model, tag+" broken", []string{"__auto__"}, []string{}, norm)...)

	// Explicit keys in a headless thread, then with an always-inject skill
	// whose allowed tools join the turn.
	tid = ttImportThread(t, c, model, map[string]any{"headless": true}, 0, nil, "")
	lines = append(lines, ttTurn(t, c, llm, "explicit headless", tid, model, tag+" headless", []string{"Read", "Grep"}, []string{}, norm)...)
	always := uniq("ct-ttk-always")
	ctWriteSkill(t, ctPersonalSkillsPath(t, c), always, ctSkillMD(always, "Always "+tag, "always-inject: true\nallowed-tools:\n  - WebFetch\n  - Glob\n", "\n# Body\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	lines = append(lines, ttTurn(t, c, llm, "explicit skill", tid, model, tag+" skill", []string{"Read"}, []string{}, norm)...)

	goldenCompare(t, "turn-tools-keys.golden.txt", lines)
}

func TestTurnToolsCatalog(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-ct-ttc", map[string]any{"apiFormat": "openai-chat"})
	srv := b7MCPServer(t, c)
	id := ctPluginID("ct-ttc")
	plugin := "plugin--" + id + "--do"
	ctInstallPlugin(t, c, id, map[string]any{"type": "tool", "permissions": []any{"tools:register"}}, ttPluginMain)
	norm := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, srv, "SRV"), id, "PLUGIN") }
	keys := []string{"Edit", "Task", "TaskOutput", "Read", "Bash", "Read", plugin, srv + "__echo", "mcp_list_resources", "AskUserQuestion"}
	tag := uniq("ct-ttc")
	var lines []string

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	lines = append(lines, ttTurn(t, c, llm, "default", tid, model, tag+" default", keys, []string{srv}, norm)...)

	ctPatchSettingsUndo(t, c, map[string]any{"tools": map[string]any{"hashlineEdit": true}, "agents": map[string]any{"subagents": false}})
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	lines = append(lines, ttTurn(t, c, llm, "hashline no subagents", tid, model, tag+" hashline", keys, []string{srv}, norm)...)

	ws := ctWorkspace(t, c, t.TempDir())
	c.put("/api/workspaces/"+esc(str(ws["id"]))+"/project-config", map[string]any{
		"restricted": map[string]any{"tools": []any{"Read", "Edit", "Bash", plugin}, "mcpServers": []any{srv}},
	}).Want(200)
	tid = str(ctThread(t, c, map[string]any{"model": model, "workspaceId": ws["id"]})["id"])
	lines = append(lines, ttTurn(t, c, llm, "boundary", tid, model, tag+" boundary", keys, []string{srv}, norm)...)

	ctPatchSettingsUndo(t, c, map[string]any{"advanced": map[string]any{"programmaticToolCalling": false}})
	tid = str(ctThread(t, c, map[string]any{"model": model})["id"])
	lines = append(lines, ttTurn(t, c, llm, "no ptc", tid, model, tag+" noptc", keys, []string{srv}, norm)...)

	goldenCompare(t, "turn-tools-catalog.golden.txt", lines)
}

const ttPluginMain = `export async function activate(context) {
  const d = context.tools.register('do', { description: 'Do it', parameters: { type: 'object', properties: {}, required: [] },
    execute: async () => 'done' });
  const r = context.tools.register('Read', { description: 'A plugin tool named like a built-in', parameters: { type: 'object', properties: {}, required: [] },
    execute: async () => 'read' });
  return { dispose() { d.dispose(); r.dispose(); } };
}
`

// ttImportThread imports a thread (POST /api/data/import) with the given
// metadata and enable_artifacts. When picks is non-nil it holds an earlier
// user/assistant exchange whose assistant message carries picks as
// metadata.autoSelectedTools and, when found is set, a ToolSearch step that
// found that tool.
func ttImportThread(t *testing.T, c *ctClient, model string, meta map[string]any, artifacts int, picks []any, found string) string {
	t.Helper()
	tid := uniq("ct-ttk-thread")
	u, a := tid+"-u1", tid+"-a1"
	var msgs []any
	if picks != nil {
		parts := []any{map[string]any{"type": "text", "text": "earlier answer"}}
		if found != "" {
			parts = append([]any{map[string]any{
				"type": "tool-ToolSearch", "toolCallId": "call_tt_search", "state": "output-available",
				"input":  map[string]any{"query": "find"},
				"output": map[string]any{"query": "find", "found": 1, "tools": []any{map[string]any{"id": found, "name": found, "type": "builtin"}}},
			}}, parts...)
		}
		msgs = []any{
			map[string]any{"id": u, "role": "user", "parts": []any{map[string]any{"type": "text", "text": "earlier question"}},
				"_depth": 0, "_createdAt": "2026-01-01T00:00:00.000Z"},
			map[string]any{"id": a, "role": "assistant", "parts": parts, "_parentId": u, "_depth": 1,
				"_createdAt": "2026-01-01T00:00:01.000Z", "_metadata": map[string]any{"autoSelectedTools": picks}},
		}
		meta["activePath"] = []any{u, a}
	}
	c.post("/api/data/import", map[string]any{"data": map[string]any{"threads": []any{map[string]any{
		"id": tid, "title": "CT turn tools", "model": model, "enableArtifacts": artifacts, "metadata": meta,
		"createdAt": "2026-01-01T00:00:00.000Z", "updatedAt": "2026-01-01T00:00:01.000Z", "messages": msgs,
	}}}}).Want(200)
	t.Cleanup(func() { c.del("/api/threads/" + esc(tid)) })
	return tid
}

// ttTurn runs one turn and returns "<label>: <n> tools", the offered tool
// names in order, and Edit's declaration digest when Edit is offered.
func ttTurn(t *testing.T, c *ctClient, llm *mockllm.Server, label, tid, model, text string, tools, mcp []string, norm func(string) string) []string {
	t.Helper()
	llm.On(func(r *mockllm.Request) bool { return r.Stream && r.IsGeneration() && strings.Contains(r.LastUserText(), text) }, mockllm.Reply{Text: "done"})
	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": mcp, "tools": tools,
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("%s: turn did not complete; types %v", label, evTypes(evs))
	}
	var req *mockllm.Request
	for _, r := range llm.RequestsOf(mockllm.KindChat) {
		if r.Stream && r.IsGeneration() && strings.Contains(r.LastUserText(), text) {
			req = &r
			break
		}
	}
	if req == nil {
		t.Fatalf("%s: no generation request", label)
	}
	var body struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("%s: request body: %v", label, err)
	}
	var names []string
	edit := ""
	for _, v := range body.Tools {
		fn, _ := v["function"].(map[string]any)
		name, _ := fn["name"].(string)
		names = append(names, norm(name))
		if name == "Edit" {
			edit = " Edit " + canonicalDigest(t, v)
		}
	}
	return []string{label + ": " + itoa(len(names)) + " tools" + edit, "  " + strings.Join(names, " ")}
}
