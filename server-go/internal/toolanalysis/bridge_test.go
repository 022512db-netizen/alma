package toolanalysis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/toolgen"
)

func bridgeRun(t *testing.T, b *Bridge, body string) []string {
	t.Helper()
	w := httptest.NewRecorder()
	b.ServeHTTP(w, httptest.NewRequest(http.MethodPost, NodeBridgePath, strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	return strings.Split(strings.TrimSuffix(w.Body.String(), "\n"), "\n")
}

func TestBridge(t *testing.T) {
	no := false
	var gotSystem, gotPrompt string
	b := &Bridge{Darwin: &no, Generate: func(ctx context.Context, pid, mid, system, prompt string) (*Response, bool, error) {
		if pid != "p1" || mid != "m1" {
			t.Fatalf("model %s:%s", pid, mid)
		}
		gotSystem, gotPrompt = system, prompt
		Ready(ctx)
		in, out := 7, 3
		return &Response{Text: `{"tools":["bash","Task","srv__look","nope"],"reasoning":"r"}`, InputTokens: &in, OutputTokens: &out}, true, nil
	}}
	lines := bridgeRun(t, b, `{"message":"run ls","context":[{"role":"user","text":"before"}],"mcpTools":[{"id":"srv__look","name":"look","description":"Looks","serverName":"srv"}],"model":"p1:m1","relayConnected":false}`)
	want := []string{
		`{"type":"progress","stage":"analyzing","message":"Analyzing your request..."}`,
		`{"type":"progress","stage":"selecting","message":"Selecting tools..."}`,
		`{"type":"progress","stage":"ready","message":"Selected 4 tools","selectedTools":["Bash","Task","TaskOutput","srv__look"]}`,
		`{"type":"result","result":{"tools":["Bash","Task","TaskOutput"],"mcpTools":["srv__look"],"reasoning":"r","usage":{"promptTokens":7,"completionTokens":3,"totalTokens":10}}}`,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(gotSystem, "srv__look") || !strings.Contains(gotPrompt, "before") || !strings.Contains(gotPrompt, "run ls") {
		t.Fatalf("prompt:\n%s\n---\n%s", gotSystem, gotPrompt)
	}

	// No tool model: the empty result, no stages.
	lines = bridgeRun(t, b, `{"message":"x","model":""}`)
	if len(lines) != 1 || lines[0] != `{"type":"result","result":{"tools":[],"mcpTools":[],"reasoning":"No tool model configured"}}` {
		t.Fatalf("no model: %v", lines)
	}
	// A provider Go does not build: Node's.
	b.Generate = func(context.Context, string, string, string, string) (*Response, bool, error) {
		return nil, false, toolgen.ErrNode
	}
	lines = bridgeRun(t, b, `{"message":"x","model":"p1:m1"}`)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], `{"type":"fallback"`) {
		t.Fatalf("defer: %v", lines)
	}
	// An unavailable provider: Node's empty result, and no analyzing stage.
	b.Generate = func(context.Context, string, string, string, string) (*Response, bool, error) { return nil, false, nil }
	lines = bridgeRun(t, b, `{"message":"x","model":"p1:m1"}`)
	if len(lines) != 1 || lines[0] != `{"type":"result","result":{"tools":[],"mcpTools":[],"reasoning":"Tool model provider not available"}}` {
		t.Fatalf("unavailable: %v", lines)
	}
}

func TestChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_TOOL_ANALYSIS", "")
	got := ChildEnv([]string{"A=1", Env + "=old"}, "http://127.0.0.1:9")
	if strings.Join(got, " ") != "A=1 "+Env+"=http://127.0.0.1:9" {
		t.Fatalf("%v", got)
	}
	t.Setenv("ALMA_NODE_TOOL_ANALYSIS", "1")
	if got := ChildEnv([]string{Env + "=old"}, "u"); len(got) != 0 {
		t.Fatalf("off: %v", got)
	}
}
