package server

import (
	"os"
	"path/filepath"
	"testing"
)

// G418: why Go left tasks.json to Node, a fixed phrase for the wake.
func TestG418IdleTasksWhy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	defer func() { idleTaskFile = old }()

	for in, want := range map[string]string{
		`[{"id":"c","status":"failed"}]`:  "",
		`{"a":1}`:                         "",
		`[{"id":"r","status":"running"}]`: "a cut-off task",
		`[{"id":7}]`:                      "task id not a string",
		`[null]`:                          "task record not an object",
		`[{"id":"s","t":"\ud800"}]`:       "", // G456
		`[{"id":"s","t":"\uD800"}]`:       "tasks file lone surrogate",
		`[`:                               "tasks file not JSON",
	} {
		if err := os.WriteFile(p, []byte(in), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, why := loadIdleTasksWhy(); why != want {
			t.Errorf("%s: why %q, want %q", in, why, want)
		}
	}
	got := bridgeWakeReason("nodebridge.(*Client).AgentTasks <- server.(*Server).agentTasks", "a cut-off task")
	if _, clean := cleanWakeReason(got); clean != got {
		t.Errorf("the wake reason is cleaned: %q", clean)
	}
}
