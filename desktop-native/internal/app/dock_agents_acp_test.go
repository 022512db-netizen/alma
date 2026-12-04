package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// GuanM's Subagents tab stayed empty while subagents ran: a Claude Code
// Task through ACP is a part named after its title, and a chat with no
// folder never bound the dock's thread. Both now list the subagent.
func TestArtAgentTasksACPTaskInUnboundChat(t *testing.T) {
	a := &App{states: map[string]*threadState{}}
	a.routed = "t1"
	m := outRunsMsg("m1", "assistant", "", "")
	m.Message.Parts = []api.Part{
		{Type: "tool-Explore auth code", ToolCallID: "c1", State: "input-available",
			Input: json.RawMessage(`{"subagent_type":"Explore","description":"Explore auth code","prompt":"Find the login flow"}`)},
		{Type: "tool-Agent", ToolCallID: "c2", State: "output-available",
			Input: json.RawMessage(`{"subagent_type":"general-purpose","description":"Write tests","prompt":"…"}`)},
		{Type: "tool-Run tests", ToolCallID: "c3", State: "output-available",
			Input: json.RawMessage(`{"command":"go test ./..."}`)},
	}
	a.states["t1"] = &threadState{id: "t1", data: &api.ThreadWithMessages{Messages: []api.Message{m}}}
	s := &artState{} // no workspace bound: threadID is ""

	tasks := a.artAgentTasks(s)
	if len(tasks) != 2 {
		t.Fatalf("tasks = %d, want 2 (ACP Task + Agent): %+v", len(tasks), tasks)
	}
	by := map[string]outTask{}
	for _, tk := range tasks {
		by[tk.title] = tk
	}
	if tk, ok := by["Explore auth code"]; !ok || tk.kind != "Explore" || !tk.running {
		t.Errorf("ACP task = %+v", tk)
	}
	if tk, ok := by["Write tests"]; !ok || tk.running {
		t.Errorf("Agent task = %+v", tk)
	}
}
