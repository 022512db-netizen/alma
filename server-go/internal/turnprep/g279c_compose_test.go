package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG279c2ComposeACP: an ACP turn Go prepared composes its agent (acp),
// leaves Node's model unbuilt with the wire-safe estimate, has no active
// set, and no lead gate; one Node prepares stays Node's.
func TestG279c2ComposeACP(t *testing.T) {
	env := map[string]string{"HOME": "/h", "ALMA_GO_ACP_URL": "http://127.0.0.1:1/__acp"}
	att := jsonx.NewObject()
	att.Set("modelId", "agent-model")
	att.Set("imageOutput", false)
	acp := &nodebridge.TurnACP{Config: nodebridge.TurnACPConfig{Command: "agent", Cwd: "/w"}, AcpCommand: "claude-code-acp", ReasoningEffort: "high"}
	q := &Request{Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Attempt: att,
		Messages: []any{}, Keys: []string{"Bash"}, ACP: acp}
	run := func() *Composed {
		c := &Composed{P: &nodebridge.TurnPrepareResponse{Provider: &nodebridge.TurnProvider{Type: "acp"}},
			Owned: map[string]bool{"provider": true}, Not: map[string]string{}}
		composeFlags(q, c)
		return c
	}
	c := run()
	if !c.Owned["acp"] || c.P.ACP != acp || c.P.AIModelInGo || !c.P.UseWireSafeBinaryCompactionEstimate ||
		!c.Owned["aiModelInGo"] || !c.Owned["useWireSafeBinaryCompactionEstimate"] || !c.P.IsAcpProvider {
		t.Fatalf("go acp: owned %v %+v", c.Owned, c.P)
	}
	delete(env, "ALMA_GO_ACP_URL")
	if c := run(); c.Owned["acp"] || c.P.ACP != nil || c.Not["aiModelInGo"] == "" {
		t.Fatal("no Go host: Node's")
	}
	env["ALMA_GO_ACP_URL"] = "http://127.0.0.1:1/__acp"
	q.ACP = nil
	if c := run(); c.Owned["acp"] || c.Not["acp"] == "" {
		t.Fatal("Node prepares: Node's")
	}

	// No active set; the lead gate keeps its hands off.
	q = &Request{ThreadID: "t", Keys: []string{"Bash"}, Tools: []string{"Bash", "Write"}, ACP: acp, Lead: true,
		SkillIDs: []string{}, Memories: []any{}, Attempt: att}
	q.gateLead()
	if q.leadGated || len(q.Tools) != 2 {
		t.Fatalf("lead gate on ACP: %v", q.Tools)
	}
	c = &Composed{P: &nodebridge.TurnPrepareResponse{}, Owned: map[string]bool{}, Not: map[string]string{}}
	composeSelections(q, c)
	if !c.Owned["initialActiveTools"] || c.P.InitialActiveTools != nil || !c.Owned["effectiveToolKeys"] {
		t.Fatalf("selections: %v %v (%q)", c.Owned, c.P.InitialActiveTools, c.Not["initialActiveTools"])
	}
}
