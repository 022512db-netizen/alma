package herdr

import (
	"encoding/json"
	"testing"
)

func TestParseRewindInfo(t *testing.T) {
	var v any
	_ = json.Unmarshal([]byte(`{"supported":true,"conversation":true,"code":true,"agent":"claude","points":[
		{"id":"u1","text":"first","time":"2026-11-30T08:00:00.000Z","code":true,"modes":["both","conversation","code"]},
		{"id":"u2","text":"second","code":false,"modes":["conversation"]},
		{"text":"no id"}]}`), &v)
	info := ParseRewindInfo(v)
	if !info.Supported || len(info.Points) != 2 {
		t.Fatalf("info = %+v", info)
	}
	p := info.Points[0]
	if p.ID != "u1" || p.Text != "first" || p.Time.IsZero() || !p.Can(RewindBoth) || !p.Can(RewindCode) {
		t.Errorf("first point = %+v", p)
	}
	if q := info.Points[1]; q.Can(RewindCode) || !q.Can(RewindConversation) || !q.Time.IsZero() {
		t.Errorf("second point = %+v", q)
	}
}

func TestParseRewindChanges(t *testing.T) {
	var v any
	_ = json.Unmarshal([]byte(`{"files":3,"insertions":10,"deletions":4,"paths":["a.go","b.go"]}`), &v)
	c := parseRewindChanges(v)
	if c == nil || c.Files != 3 || c.Insertions != 10 || c.Deletions != 4 || len(c.Paths) != 2 {
		t.Fatalf("changes = %+v", c)
	}
	if parseRewindChanges(nil) != nil {
		t.Error("no changes should be nil")
	}
}

// Every agent's "/" list has Alma's /rewind once, agy's own replaced.
func TestRewindCommandForEveryAgent(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "pi", "omp", "agy"} {
		n := 0
		for _, c := range BuiltinSlashCommands(agent) {
			if c.Name == "rewind" {
				n++
				if c.Description != RewindCommand.Description {
					t.Errorf("%s: /rewind is the agent's own (%q)", agent, c.Description)
				}
			}
		}
		if n != 1 {
			t.Errorf("%s has /rewind %d times", agent, n)
		}
	}
	if BuiltinSlashCommands("bash") != nil {
		t.Error("a shell got commands")
	}
	if !IsRewindCommand(" /rewind \n") || IsRewindCommand("/rewind me") || IsRewindCommand("rewind") {
		t.Error("IsRewindCommand")
	}
}

func TestRewindErrorMessage(t *testing.T) {
	if got := RewindErrorMessage("agent_busy", "x"); got != "The agent is working. Stop it, then rewind." {
		t.Error(got)
	}
	if got := RewindErrorMessage("weird", "something broke"); got != "Something broke" {
		t.Error(got)
	}
}
