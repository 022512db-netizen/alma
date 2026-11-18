package settings

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestTaskAgentFixtures checks SubagentsEnabled and ResolveManagedAgent
// against Node's subagentsEnabled / resolveManagedAgentProfile
// (testdata/taskagent_fixtures.json, scripts/gen-taskagent-fixtures.sh).
func TestTaskAgentFixtures(t *testing.T) {
	raw, err := os.ReadFile("testdata/taskagent_fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Agents []struct {
			Case      string          `json:"case"`
			Agents    json.RawMessage `json:"agents"`
			AgentID   string          `json:"agentId"`
			Subagents bool            `json:"subagents"`
			Profile   *struct {
				ID              string  `json:"id"`
				Name            string  `json:"name"`
				ExecutionMode   string  `json:"executionMode"`
				Model           *string `json:"model"`
				ReasoningEffort *string `json:"reasoningEffort"`
			} `json:"profile"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Agents) < 10 {
		t.Fatalf("only %d fixtures", len(fx.Agents))
	}
	str := func(v any) *string {
		if s, ok := v.(string); ok {
			return &s
		}
		return nil
	}
	eq := func(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, c := range fx.Agents {
		agents, err := jsonx.Parse(c.Agents)
		if err != nil {
			t.Fatal(err)
		}
		if !jsonx.Truthy(agents) {
			agents = jsonx.NewObject()
		}
		n, err := normalizeManagedAgents(agents)
		if err != nil {
			t.Fatalf("%s: %v", c.Case, err)
		}
		on, err := SubagentsEnabled(n)
		if err != nil || on != c.Subagents {
			t.Errorf("%s: subagents %v %v, want %v", c.Case, on, err, c.Subagents)
		}
		p, err := ResolveManagedAgent(n, c.AgentID)
		if err == ErrAgentPromptNode && !isASCIIString(c.AgentID) {
			continue // left to Node
		}
		if err != nil {
			t.Fatalf("%s %q: %v", c.Case, c.AgentID, err)
		}
		if (p == nil) != (c.Profile == nil) {
			t.Errorf("%s %q: got %v, want %+v", c.Case, c.AgentID, p, c.Profile)
			continue
		}
		if p == nil {
			continue
		}
		w := c.Profile
		if p.Val("id") != w.ID || p.Val("name") != w.Name || p.Val("executionMode") != w.ExecutionMode ||
			!eq(str(p.Val("model")), w.Model) || !eq(str(p.Val("reasoningEffort")), w.ReasoningEffort) {
			t.Errorf("%s %q: got %s, want %+v", c.Case, c.AgentID, jsonx.Marshal(p), *w)
		}
	}
}

func TestResolveManagedAgentNode(t *testing.T) {
	n, err := normalizeManagedAgents(jsonx.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	// A non-ASCII spelling with no exact match: the canonical lookup
	// lowercases it, which this port leaves to Node.
	if _, err := ResolveManagedAgent(n, "Développeur"); err != ErrAgentPromptNode {
		t.Errorf("non-ASCII: %v", err)
	}
	if p, err := ResolveManagedAgent(n, ""); p != nil || err != nil {
		t.Errorf("empty id: %v %v", p, err)
	}
}
