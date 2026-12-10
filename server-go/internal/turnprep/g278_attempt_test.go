package turnprep

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG278GeminiActiveTools: a Gemini text model's turn composes its
// initialActiveTools when Node's R6 gate would leave AttemptCompletion to
// Go's runner (the tool in the catalog, the runner flag in the child's
// env, an ASCII model id), so a Node-less turn no longer wakes Node for
// it; the list is Node's before the runner's push.
func TestG278GeminiActiveTools(t *testing.T) {
	env := map[string]string{"HOME": "/h", "ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_TOOL_CATALOG_IN_RUNNER": "1"}
	att := jsonx.NewObject()
	att.Set("modelId", "google/gemini-2.5-pro")
	att.Set("providerType", "openrouter")
	att.Set("imageOutput", false)
	q := &Request{ThreadID: "t", RetryKnown: true, TurnID: "turn-1", UIMessageID: "ui1",
		SavedUser: &SavedUserInputs{ID: "u1"}, Workspace: &WorkspaceInputs{}, SkillIDs: []string{}, Memories: []any{},
		Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}, Attempt: att, Messages: []any{},
		Keys: []string{"Bash"}, ActiveTools: []string{"Bash", "Read"}, Tools: []string{"Bash", "Read", "AttemptCompletion"},
		Stream: BuildStream(StreamInputs{ModelID: "m", OverflowDir: "/o"}), Insert: jsonx.NewObject(),
		Tail: &nodebridge.TurnSystemTail{QuickChat: true}, Head: &Head{SystemPrompt: "sys"}}
	c := Compose(q)
	if !c.Owned["initialActiveTools"] || c.P.InitialActiveTools == nil || !reflect.DeepEqual(*c.P.InitialActiveTools, []string{"Bash", "Read"}) {
		t.Fatalf("gemini in the runner: %v (%q)", c.P.InitialActiveTools, c.Not["initialActiveTools"])
	}
	if !c.Owned["attemptCompletionInGo"] || len(c.P.AttemptCompletionInGo) == 0 {
		t.Fatalf("attempt request: %q", c.Not["attemptCompletionInGo"])
	}
	for _, g := range IdleGaps(c) {
		if strings.HasPrefix(g, "initialActiveTools") {
			t.Fatalf("idle gap: %s", g)
		}
	}

	notOwned := func(name string) {
		t.Helper()
		if c := Compose(q); c.Owned["initialActiveTools"] || c.Not["initialActiveTools"] != "a Gemini text model's AttemptCompletion is Node's" {
			t.Fatalf("%s: owned %v (%q)", name, c.Owned["initialActiveTools"], c.Not["initialActiveTools"])
		}
	}
	// Not in the catalog: Node injects the tool itself.
	q.Tools = []string{"Bash", "Read"}
	notOwned("no tool")
	q.Tools = []string{"Bash", "Read", "AttemptCompletion"}
	// The runner flag off (ALMA_NODE_TURN_ATTEMPT_COMPLETION=1 drops it).
	delete(env, "ALMA_GO_TURN_TOOL_CATALOG_IN_RUNNER")
	notOwned("no flag")
	env["ALMA_GO_TURN_TOOL_CATALOG_IN_RUNNER"] = "1"
	delete(env, "ALMA_GO_BRIDGE_SECRET")
	notOwned("no secret")
	env["ALMA_GO_BRIDGE_SECRET"] = "s"
	// JS and Go lower-case a non-ASCII id differently.
	att.Set("modelId", "gemini-é")
	notOwned("non-ASCII")
	att.Set("modelId", "gemini-2.5-pro")
	att.Set("imageOutput", "no")
	notOwned("not wire-exact")
	att.Set("imageOutput", false)
	att.Set("providerType", nil)
	if c := Compose(q); !c.Owned["initialActiveTools"] {
		t.Fatalf("no provider type: %q", c.Not["initialActiveTools"])
	}
	q.AttemptWhy = "x"
	if c := Compose(q); c.Owned["initialActiveTools"] {
		t.Fatal("attempt why: owned")
	}
}
