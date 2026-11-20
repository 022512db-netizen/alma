package turns

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestToolSearchRun(t *testing.T) {
	// The cache outlives the test (-count=N reruns it).
	toolSearchCache.Lock()
	toolSearchCache.m = map[string]toolSearchCached{}
	toolSearchCache.Unlock()
	ts := &nodebridge.TurnNativeToolSearch{
		Builtin: []string{"Bash", "Read", "WebFetch"},
		Plugin:  []nodebridge.TurnNativePluginToolInfo{{ID: "hello.greet", APIName: "plugin--hello--greet", Name: "greet", PluginID: "hello", Description: "Greets"}},
	}
	mcp := []toolSearchMCP{{id: "gh__issues", name: "issues", description: "List issues", serverName: "gh", inputSchema: jsjson.Obj("type", "object"), hasSchema: true}}
	var prompts []string
	reply := ""
	var replyErr error
	calls := 0
	env := &toolSearchEnv{mcp: mcp, ts: ts,
		model: func() (any, error) { return "p1:m1", nil },
		text: func(_ context.Context, pid, mid, instructions, prompt string) (string, bool, error) {
			calls++
			if pid != "p1" || mid != "m1" {
				t.Fatalf("model %s:%s", pid, mid)
			}
			prompts = append(prompts, instructions, prompt)
			return reply, true, replyErr
		}}
	run := func(query, typ string, limit float64) string {
		t.Helper()
		in := jsjson.Obj("query", query, "type", typ, "limit", limit)
		out, err := toolSearchRun(context.Background(), env, in)
		if err != nil {
			return "ERR " + err.Error()
		}
		return jsjson.MarshalString(out)
	}

	reply = "Sure:\n```json\n{\"tools\": [\"Read\", \"gh__issues\", \"hello.greet\", \"plugin--hello--greet\", \"nope\", 3, null], \"reasoning\": \"r\"}\n```"
	got := run("files q1", "all", 20)
	want := `{"query":"files q1","found":3,"tools":[{"id":"Read","name":"Read","type":"builtin","description":"Read file contents - useful when user mentions specific files or asks about file content"},{"id":"gh__issues","name":"issues","type":"mcp","description":"List issues","serverName":"gh","inputSchema":{"type":"object"}},{"id":"plugin--hello--greet","name":"greet","type":"plugin","description":"Greets","pluginId":"hello"}],"reasoning":"r"}`
	if got != want {
		t.Fatalf("all:\n%s\n%s", got, want)
	}
	if !strings.Contains(prompts[0], "Built-in tools:\n- Bash: [builtin] Run shell commands") ||
		!strings.Contains(prompts[0], "- WebFetch: [builtin] Built-in tool: WebFetch\n\nMCP tools:\n- gh__issues: [MCP:gh] List issues\n\nPlugin tools:\n- plugin--hello--greet: [plugin:hello] Greets\n\nBased on") ||
		prompts[1] != "Search query: \"files q1\"\n\nFind all tools that match this query and return as JSON." {
		t.Errorf("prompt:\n%s\n%s", prompts[0], prompts[1])
	}
	// The cache answers the same query (trimmed) without the model, with the
	// cached object as it was.
	if got := run(" files q1 ", "all", 20); got != want || calls != 1 {
		t.Errorf("cache: %d calls\n%s", calls, got)
	}

	reply = `{"tools":["Read","gh__issues"]}`
	if got := run("mcp only", "mcp", 20); got != `{"query":"mcp only","found":1,"tools":[{"id":"gh__issues","name":"issues","type":"mcp","description":"List issues","serverName":"gh","inputSchema":{"type":"object"}}]}` {
		t.Errorf("mcp: %s", got)
	}
	reply = `{"tools":["Read","Read","Bash"]}`
	if got := run("limit", "all", 2); got != `{"query":"limit","found":1,"tools":[{"id":"Read","name":"Read","type":"builtin","description":"Read file contents - useful when user mentions specific files or asks about file content"}]}` {
		t.Errorf("limit before dedupe: %s", got)
	}
	reply = "no json here"
	if got := run("bad", "all", 20); got != `{"query":"bad","found":0,"tools":[],"error":"Failed to parse search results"}` {
		t.Errorf("parse: %s", got)
	}
	reply = "null"
	if got := run("null", "all", 20); !strings.Contains(got, `"error":"Cannot read properties of null (reading 'tools')"`) {
		t.Errorf("null: %s", got)
	}
	reply = `{"tools":{"a":1}}`
	if got := run("obj", "all", 20); got != "ERR "+errNativeFallback.Error() {
		t.Errorf("non-iterable: %s", got)
	}
	reply, replyErr = "", errors.New("Failed after 3 attempts. Last error: boom")
	if got := run("err", "all", 20); got != `{"query":"err","found":0,"tools":[],"error":"Failed after 3 attempts. Last error: boom"}` {
		t.Errorf("model error: %s", got)
	}
	replyErr = ErrToolTextNode
	if got := run("node", "all", 20); got != "ERR "+errNativeFallback.Error() {
		t.Errorf("node's provider: %s", got)
	}
	replyErr = nil
	env.model = func() (any, error) { return nil, nil }
	if got := run("nomodel", "all", 20); got != `{"query":"nomodel","found":0,"tools":[],"error":"No tool model configured"}` {
		t.Errorf("no model: %s", got)
	}
	env.model = func() (any, error) { return "plain", nil }
	if got := run("badmodel", "all", 20); got != `{"query":"badmodel","found":0,"tools":[],"error":"Invalid tool model format"}` {
		t.Errorf("bad model: %s", got)
	}
}
