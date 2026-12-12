package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG419ACPNoTools: an ACP turn the Go server runs with no MCP tool has
// Node's undefined selectedTools: toolDefinitionTokens 0 and an overhead
// whose tools are null. An ACP agent Node prepares, or a turn with no
// tools that is not ACP, still says why.
func TestG419ACPNoTools(t *testing.T) {
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "s", "ALMA_GO_TURN_SYSTEM_PROMPT_IN_RUNNER": "1"}
	q := &Request{Head: &Head{SystemPrompt: "hello world"}, Tools: []string{}, Native: &NativeInputs{Getenv: func(k string) string { return env[k] }}}
	mk := func(acp bool) *Composed {
		c := newComposed("tools", "systemPrompt", "systemTailInGo", "initialActiveTools", "promptCacheInGo")
		c.P.Tools = []nodebridge.TurnTool{}
		c.P.SystemTailInGo, c.P.PromptCacheInGo = &nodebridge.TurnSystemTail{}, true
		if acp {
			c.P.ACP = &nodebridge.TurnACP{AcpCommand: "claude-code-acp"}
		}
		return c
	}

	c := mk(true)
	if tdt, why := goToolDefinitionTokens(q, c.P); tdt != 0 || why != "" {
		t.Fatalf("tokens %v %q", tdt, why)
	}
	composeOverhead(q, c)
	if !c.Owned["compactOverhead"] {
		t.Fatalf("not composed: %q", c.Not["compactOverhead"])
	}
	sys := float64(acpsession.EstimateTokens("hello world"))
	o := c.P.CompactOverhead
	if o.SystemPromptTokens != sys || *o.Remembered != sys || o.Tools != nil {
		t.Fatalf("overhead: %s", jsonx.Marshal(o))
	}
	if got := string(jsonx.Marshal(o)); got != `{"systemPromptTokens":`+string(jsonx.Marshal(sys))+`,"remembered":`+string(jsonx.Marshal(sys))+`,"tools":null}` {
		t.Errorf("wire %s", got)
	}

	c = mk(false)
	if _, why := goToolDefinitionTokens(q, c.P); why != "no tools" {
		t.Errorf("not ACP: %q", why)
	}
	composeOverhead(q, c)
	if c.Owned["compactOverhead"] || c.Not["compactOverhead"] != "no tools" {
		t.Errorf("not ACP composed: %q", c.Not["compactOverhead"])
	}
}
