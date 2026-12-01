package turnprep

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func shellComposed() (*Request, *Composed) {
	ws, user, vision := "/w", "th--u", true
	active := []string{"Read"}
	p := &nodebridge.TurnPrepareResponse{ThreadID: "th", MessageStorageID: "th--a", ProviderID: "p", ModelID: "m",
		EffectiveToolKeys: []string{"files"}, InitialActiveTools: &active, WorkspacePath: &ws,
		SavedUserMessageID: &user, TurnVisionInput: &vision,
		Tools: []nodebridge.TurnTool{{Name: "Read"}, {Name: "Bash"}}}
	c := &Composed{P: p, Owned: map[string]bool{}, Not: map[string]string{}}
	c.own(shellKeys...)
	q := &Request{ThreadID: "th", ModelWire: &ModelWireInputs{Model: "p:m"}, Source: "cron",
		ToolsFrame: &ToolsFrameInputs{ToolKeys: []any{"__auto__"}}, SkillsRequired: []string{"Bash"}}
	return q, c
}

func TestComposeToolShell(t *testing.T) {
	q, c := shellComposed()
	composeToolShell(q, c)
	if c.P.ToolShell == nil {
		t.Fatal(c.ToolShellWhy)
	}
	got, _ := json.Marshal(c.P.ToolShell)
	want := `{"threadId":"th","model":"p:m","toolKeys":["__auto__"],"effectiveSkillIds":[],"skillRequiredTools":["Bash"],` +
		`"effectiveToolKeys":["files"],"activeTools":["Read"],"workspacePath":"/w","workspaceHostId":null,"source":"cron",` +
		`"messageStorageId":"th--a","userMessageId":"th--u","visionInput":true,"tools":["Read","Bash"]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// What goToolShellRequestFromWire reads as unset.
	q, c = shellComposed()
	q.ToolsFrame.ToolKeys = nil
	c.P.InitialActiveTools, c.P.SavedUserMessageID, c.P.TurnVisionInput = nil, nil, nil
	q.Source = ""
	composeToolShell(q, c)
	got, _ = json.Marshal(c.P.ToolShell)
	if s := string(got); strings.Contains(s, "toolKeys") || !strings.Contains(s, `"activeTools":null`) ||
		strings.Contains(s, "userMessageId") || strings.Contains(s, "visionInput") || strings.Contains(s, "source") {
		t.Fatal(s)
	}
	if b, _ := json.Marshal(c.P); strings.Contains(string(b), "toolShell") {
		t.Fatal("never on the turn_run wire:", string(b))
	}

	for name, f := range map[string]func(q *Request, c *Composed){
		"a key not composed": func(_ *Request, c *Composed) {
			c.Owned["effectiveToolKeys"] = false
			c.Not["effectiveToolKeys"] = "why"
		},
		"no model":         func(q *Request, _ *Composed) { q.ModelWire = nil },
		"no tools frame":   func(q *Request, _ *Composed) { q.ToolsFrame, q.ToolsFrameWhy = nil, "frame why" },
		"odd tool keys":    func(q *Request, _ *Composed) { q.ToolsFrame.ToolKeys = []any{1.0} },
		"no skills answer": func(q *Request, _ *Composed) { q.SkillsRequired, q.SkillsWhy = nil, "skills why" },
	} {
		q, c := shellComposed()
		f(q, c)
		composeToolShell(q, c)
		if c.P.ToolShell != nil || c.ToolShellWhy == "" {
			t.Errorf("%s: shell %v why %q", name, c.P.ToolShell, c.ToolShellWhy)
		}
	}
}
