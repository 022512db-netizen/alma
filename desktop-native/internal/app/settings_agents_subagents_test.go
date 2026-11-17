package app

import "testing"

// Sub-agents sit under Agents' Advanced fold; switching them off saves
// agents.subagents=false (the server then leaves the Task tool out) and
// keeps the rest of the crew settings.
func TestSettingsAgentsSubagentsSwitch(t *testing.T) {
	sAdvOpen = map[string]bool{}
	t.Cleanup(func() { sAdvOpen = map[string]bool{} })
	sh := newSettingsHarness(t, "agents", 4000)
	sh.frames(20)
	if sh.tt.HasText("Sub-agents") {
		t.Fatal("Sub-agents shows while Advanced is shut")
	}
	sh.click(t, "Advanced")
	sh.frames(30)
	sh.clickSwitch(t, "Sub-agents")
	sh.waitPut(t, 1)
	sh.mu.Lock()
	body := sh.puts[len(sh.puts)-1]
	sh.mu.Unlock()
	ag, _ := body["agents"].(map[string]any)
	if ag == nil || ag["subagents"] != false || ag["enabled"] != true || ag["subagentFastMode"] != "inherit" {
		t.Fatalf("saved agents: %v", ag)
	}
	if o := agNormalize(ag); o.subagents || len(o.profiles) == 0 {
		t.Fatalf("normalized: %+v", o)
	}
	if o := agNormalize(map[string]any{}); !o.subagents {
		t.Fatal("sub-agents default to on")
	}
}
