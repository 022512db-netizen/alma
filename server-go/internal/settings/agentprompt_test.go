package settings

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestSubagentManagedPrompts checks the managed-agent blocks against
// Node's own getManagedAgentSystemPrompt / getManagedAgentCatalogPrompt
// (testdata/agentprompt_fixtures.json, scripts/gen-agentprompt-fixtures.sh).
func TestSubagentManagedPrompts(t *testing.T) {
	raw, err := os.ReadFile("testdata/agentprompt_fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Case    string          `json:"case"`
		Agents  json.RawMessage `json:"agents"`
		AgentID string          `json:"agentId"`
		Profile string          `json:"profile"`
		Catalog string          `json:"catalog"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatalf("only %d fixtures", len(cases))
	}
	for _, c := range cases {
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
		profile, catalog, err := SubagentManagedPrompts(n, c.AgentID)
		if err != nil {
			t.Fatalf("%s %q: %v", c.Case, c.AgentID, err)
		}
		if profile != c.Profile {
			t.Errorf("%s %q profile:\n got %q\nwant %q", c.Case, c.AgentID, profile, c.Profile)
		}
		if catalog != c.Catalog {
			t.Errorf("%s %q catalog:\n got %q\nwant %q", c.Case, c.AgentID, catalog, c.Catalog)
		}
	}
}

// Values the TS code would print in its own way are left to Node.
func TestSubagentManagedPromptsNode(t *testing.T) {
	for name, agents := range map[string]string{
		"numeric executionMode": `{"profiles":[{"id":"x","name":"X","executionMode":7}]}`,
		"non-ASCII target":      `{"profiles":[{"id":"x","name":"X","delegatesTo":["ünknown"]}]}`,
	} {
		v, err := jsonx.Parse([]byte(agents))
		if err != nil {
			t.Fatal(err)
		}
		n, err := normalizeManagedAgents(v)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := SubagentManagedPrompts(n, "x"); err != ErrAgentPromptNode {
			t.Errorf("%s: %v", name, err)
		}
	}
}
