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
	if !sh.tt.HasText("Steps per sub-agent run") {
		t.Fatal("the sub-agent step budget is missing from Advanced")
	}
	sh.clickSwitch(t, "Sub-agents")
	sh.waitPut(t, 1)
	sh.mu.Lock()
	body := sh.puts[len(sh.puts)-1]
	sh.mu.Unlock()
	ag, _ := body["agents"].(map[string]any)
	if ag == nil || ag["subagents"] != false || ag["enabled"] != true || ag["subagentFastMode"] != "inherit" || ag["subagentMaxSteps"] != float64(100) {
		t.Fatalf("saved agents: %v", ag)
	}
	if o := agNormalize(ag); o.subagents || len(o.profiles) == 0 {
		t.Fatalf("normalized: %+v", o)
	}
	if o := agNormalize(map[string]any{}); !o.subagents {
		t.Fatal("sub-agents default to on")
	}
}

// agSteps is normalizeSubagentMaxSteps (alma-releases#71): rounded and
// clamped to 10-500, 100 when missing or not a number; a saved budget
// survives a round trip through the page.
func TestSettingsAgentsMaxSteps(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int
	}{
		{nil, 100}, {float64(200), 200}, {"250", 250}, {float64(3), 10},
		{float64(9000), 500}, {120.5, 121}, {"lots", 100}, {true, 100},
	} {
		if got := agSteps(c.in); got != c.want {
			t.Errorf("agSteps(%v) = %d, want %d", c.in, got, c.want)
		}
	}
	o := agNormalize(map[string]any{"subagentMaxSteps": float64(250)})
	if o.maxSteps != 250 || agToJSON(o)["subagentMaxSteps"] != 250 {
		t.Fatalf("round trip: %d %v", o.maxSteps, agToJSON(o)["subagentMaxSteps"])
	}
}
