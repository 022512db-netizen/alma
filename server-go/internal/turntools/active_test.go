package turntools

import (
	"reflect"
	"testing"
)

// TestGateChosenTools: turn-tool-gate.ts gateChosenTools — the picked tools,
// the always-on ones, the skills' and the artifact tools with companions, in
// the catalog's order; the active list keeps its own order first; never
// ToolSearch.
func TestGateChosenTools(t *testing.T) {
	catalog := []string{"ToolSearch", "Bash", "BashOutput", "KillShell", "Task", "TaskOutput", "WebFetch", "Read", "pieChart", "Grep"}
	gated, active := GateChosenTools(catalog, []string{"WebFetch", "ToolSearch", "Grep"}, []string{"WebFetch", "Task"}, []string{"Grep"}, false)
	if want := []string{"Task", "TaskOutput", "WebFetch", "pieChart", "Grep"}; !reflect.DeepEqual(gated, want) {
		t.Fatalf("gated %v, want %v", gated, want)
	}
	if want := []string{"WebFetch", "Grep", "Task", "pieChart", "TaskOutput"}; !reflect.DeepEqual(active, want) {
		t.Fatalf("active %v, want %v", active, want)
	}
	gated, active = GateChosenTools(catalog, []string{}, []string{}, []string{}, true)
	if want := []string{"Bash", "BashOutput", "KillShell", "Read", "pieChart"}; !reflect.DeepEqual(gated, want) {
		t.Fatalf("artifacts gated %v, want %v", gated, want)
	}
	if want := []string{"pieChart", "Read", "Bash", "BashOutput", "KillShell"}; !reflect.DeepEqual(active, want) {
		t.Fatalf("artifacts active %v, want %v", active, want)
	}
}
