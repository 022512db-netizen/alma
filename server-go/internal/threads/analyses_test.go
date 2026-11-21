package threads

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func analysesObj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// R7b1: each section's progress becomes its broadcast in order, its result
// or fallback its answer; a section past the cap is answered timeout after
// the "… timed out" broadcast and says nothing more; a section not asked
// for is not run and not answered.
func TestTurnAnalysesSections(t *testing.T) {
	old := preTurnAnalysisTimeout
	preTurnAnalysisTimeout = 200 * time.Millisecond
	t.Cleanup(func() { preTurnAnalysisTimeout = old })
	release := make(chan struct{})
	var skillsRan bool
	s := &Service{Analyses: &TurnAnalyses{
		Tools: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
			if !strings.Contains(string(raw), `"model":"p:m"`) {
				t.Errorf("tools body %s", raw)
			}
			emit(analysesObj("type", "progress", "stage", "analyzing", "message", "Analyzing your request..."))
			emit(analysesObj("type", "progress", "stage", "ready", "message", "Selected 1 tool", "selectedTools", []any{"Bash"}))
			emit(analysesObj("type", "result", "result", analysesObj("tools", []any{"bash"})))
		},
		Memory: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
			emit(analysesObj("type", "progress", "stage", "retrieving", "message", "Retrieving memories..."))
			<-release // past the cap
			emit(analysesObj("type", "progress", "stage", "ready", "message", "late"))
			emit(analysesObj("type", "result", "result", analysesObj("context", "late")))
		},
		Skills: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) { skillsRan = true },
	}}
	in, _ := jsonx.Parse([]byte(`{"op":"turn_analyses","reqId":"a1","threadId":"t1","tools":{"message":"hi","model":"p:m"},"memory":{"message":"hi","threadId":"t1"}}`))
	var mu sync.Mutex
	var got []string
	out := s.runTurnAnalyses("t1", in.(*jsonx.Object), func(_ context.Context, typ string, data *jsonx.Object) error {
		mu.Lock()
		got = append(got, typ+" "+jsonx.MarshalString(data))
		mu.Unlock()
		return nil
	})
	close(release)
	time.Sleep(50 * time.Millisecond) // a late progress must not be pushed
	if skillsRan {
		t.Fatal("skills ran without a section")
	}
	if a := jsonx.MarshalString(out); a != `{"tools":{"result":{"tools":["bash"]}},"memory":{"timeout":true}}` {
		t.Fatalf("answer %s", a)
	}
	mu.Lock()
	defer mu.Unlock()
	var tools, memory []string
	for _, g := range got {
		if strings.HasPrefix(g, "tool_analysis_progress ") {
			tools = append(tools, g)
		} else {
			memory = append(memory, g)
		}
	}
	wantTools := []string{
		`tool_analysis_progress {"threadId":"t1","stage":"analyzing","message":"Analyzing your request..."}`,
		`tool_analysis_progress {"threadId":"t1","stage":"ready","message":"Selected 1 tool","selectedTools":["Bash"]}`,
	}
	wantMemory := []string{
		`memory_retrieval_progress {"threadId":"t1","stage":"retrieving","message":"Retrieving memories..."}`,
		`memory_retrieval_progress {"threadId":"t1","stage":"ready","message":"Memory retrieval timed out","retrievedMemories":[]}`,
	}
	if strings.Join(tools, "\n") != strings.Join(wantTools, "\n") || strings.Join(memory, "\n") != strings.Join(wantMemory, "\n") {
		t.Fatalf("broadcasts:\n%s", strings.Join(got, "\n"))
	}
}

// A fallback, a run that ends with no result, and a section with no runner
// are each answered fallback: Node runs that analysis itself.
func TestTurnAnalysesFallback(t *testing.T) {
	s := &Service{Analyses: &TurnAnalyses{
		Tools: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
			emit(analysesObj("type", "fallback", "reason", "plugin"))
		},
		Memory: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {},
	}}
	in, _ := jsonx.Parse([]byte(`{"threadId":"t1","tools":{},"memory":{},"skills":{}}`))
	out := s.runTurnAnalyses("t1", in.(*jsonx.Object), func(context.Context, string, *jsonx.Object) error { return nil })
	if a := jsonx.MarshalString(out); a != `{"tools":{"fallback":"plugin"},"memory":{"fallback":"no result"},"skills":{"fallback":"off"}}` {
		t.Fatalf("answer %s", a)
	}
}

func TestTurnAnalysesChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_ANALYSES", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	if env := TurnAnalysesChildEnv([]string{"A=1", TurnAnalysesEnv + "=0"}, true); strings.Join(env, " ") != "A=1 "+TurnAnalysesEnv+"=1" {
		t.Fatalf("env %v", env)
	}
	for _, k := range []string{"ALMA_NODE_GEN_ANALYSES", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "1")
		if env := TurnAnalysesChildEnv(nil, true); len(env) != 0 {
			t.Fatalf("%s=1: env %v", k, env)
		}
		t.Setenv(k, "")
	}
	if env := TurnAnalysesChildEnv(nil, false); len(env) != 0 {
		t.Fatalf("no Go turns: env %v", env)
	}
}
