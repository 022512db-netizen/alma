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

// Why the memory search came up short reaches the app: both were dropped
// here, so a server with no embedding model never said so (Discord: fan).
func TestTurnAnalysesMemoryHints(t *testing.T) {
	s := &Service{Analyses: &TurnAnalyses{Memory: func(_ context.Context, _ []byte, emit func(*jsonx.Object)) {
		emit(analysesObj("type", "progress", "stage", "ready", "message", "a", "retrievedMemories", []any{}, "noEmbeddingModel", true))
		emit(analysesObj("type", "progress", "stage", "ready", "message", "b", "retrievedMemories", []any{}, "error", "HTTP 404"))
		emit(analysesObj("type", "result", "result", nil))
	}}}
	in, _ := jsonx.Parse([]byte(`{"memory":{"message":"hi","threadId":"t1"}}`))
	var got []string
	s.runTurnAnalyses("t1", in.(*jsonx.Object), func(_ context.Context, _ string, data *jsonx.Object) error {
		got = append(got, jsonx.MarshalString(data))
		return nil
	})
	want := `{"threadId":"t1","stage":"ready","message":"a","retrievedMemories":[],"noEmbeddingModel":true}
{"threadId":"t1","stage":"ready","message":"b","retrievedMemories":[],"error":"HTTP 404"}`
	if g := strings.Join(got, "\n"); g != want {
		t.Fatalf("broadcasts:\n%s", g)
	}
}

// The tool and skill picks are a head start: the reply waits for them
// analysisHeadStart (or the frame's waitMs), not the full cap, while the
// memory retrieval it needs keeps the cap (X: @Xezn_w). A slow tool model is
// cancelled, not left running.
func TestTurnAnalysesHeadStart(t *testing.T) {
	oldCap, oldHead := preTurnAnalysisTimeout, analysisHeadStart
	preTurnAnalysisTimeout, analysisHeadStart = 5*time.Second, 50*time.Millisecond
	t.Cleanup(func() { preTurnAnalysisTimeout, analysisHeadStart = oldCap, oldHead })
	var cancelled sync.WaitGroup
	cancelled.Add(2)
	slow := func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
		defer cancelled.Done()
		select { // a tool model that answers in 10 s
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
			emit(analysesObj("type", "result", "result", analysesObj("x", 1)))
		}
	}
	s := &Service{Analyses: &TurnAnalyses{
		Tools:  slow,
		Skills: slow,
		Memory: func(ctx context.Context, raw []byte, emit func(*jsonx.Object)) {
			time.Sleep(150 * time.Millisecond) // past the head start, inside the cap
			emit(analysesObj("type", "result", "result", analysesObj("context", "m")))
		},
	}}
	in, _ := jsonx.Parse([]byte(`{"threadId":"t1","tools":{},"memory":{},"skills":{}}`))
	start := time.Now()
	out := s.runTurnAnalyses("t1", in.(*jsonx.Object), func(context.Context, string, *jsonx.Object) error { return nil })
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("waited %s for the tool model", d)
	}
	if a := jsonx.MarshalString(out); a != `{"tools":{"timeout":true},"memory":{"result":{"context":"m"}},"skills":{"timeout":true}}` {
		t.Fatalf("answer %s", a)
	}
	cancelled.Wait()

	// waitMs: the frame's own wait for a section (hidden unpicked skills keep the cap).
	w, _ := jsonx.Parse([]byte(`{"waitMs":{"skills":30000,"tools":"x"}}`))
	wo := w.(*jsonx.Object)
	if got := sectionWait(wo, "skills"); got != 5*time.Second {
		t.Fatalf("skills wait %s, want the cap", got)
	}
	if got := sectionWait(wo, "tools"); got != 50*time.Millisecond {
		t.Fatalf("tools wait %s, want the head start", got)
	}
	if got := sectionWait(wo, "memory"); got != 5*time.Second {
		t.Fatalf("memory wait %s, want the cap", got)
	}
	w, _ = jsonx.Parse([]byte(`{"waitMs":{"tools":120}}`))
	if got := sectionWait(w.(*jsonx.Object), "tools"); got != 120*time.Millisecond {
		t.Fatalf("tools wait %s, want 120ms", got)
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

// chat.autoSelectWaitSeconds, as electron/pre-turn-analysis.ts headStartMs
// reads it (Discord: jujuxia).
func TestHeadStartMs(t *testing.T) {
	for _, c := range []struct {
		in   any
		want float64
	}{{nil, 2000}, {"10", 2000}, {0.0, 2000}, {-3.0, 2000}, {10.0, 10000}, {0.2, 1000}, {120.0, 30000}} {
		if got := HeadStartMs(c.in); got != c.want {
			t.Errorf("HeadStartMs(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}
