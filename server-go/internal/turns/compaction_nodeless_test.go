package turns

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/ai/providerutils"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/store"
)

// A Node-less turn (the idle driver's: a plain send since G24) has no Node
// to answer /turn/compact or to take the overhead_remembered frame. Its
// mid-turn compaction must still compact: before, a step whose fixed
// overhead had moved (Read or a ToolSearch tool activated) or whose summary
// model was not the turn's asked Node, nothing answered, and the context
// grew past the window unchecked (X: @xueruiok, 170% and 300%).

// downNodeBridge is the bridge with no Node process behind it.
type downNodeBridge struct {
	noNodeBridge
	mu       sync.Mutex
	compacts int
}

func (b *downNodeBridge) TurnCompact(context.Context, nodebridge.TurnCompactRequest) (*nodebridge.TurnCompactResponse, error) {
	b.mu.Lock()
	b.compacts++
	b.mu.Unlock()
	return nil, errors.New("nodebridge: Node server is not running")
}

// downNodeHub is the threads hub with no Node on its upstream socket.
type downNodeHub struct {
	mu     sync.Mutex
	types  []string
	pushes int
}

func (h *downNodeHub) Broadcast(_ context.Context, typ string, _ any, _ []string) error {
	h.mu.Lock()
	h.types = append(h.types, typ)
	h.mu.Unlock()
	return nil
}
func (h *downNodeHub) Fence(context.Context) error { return nil }
func (h *downNodeHub) PushFrame(context.Context, []byte) error {
	h.mu.Lock()
	h.pushes++
	h.mu.Unlock()
	return errors.New("threads: upstream down")
}

var nodeLessOverheadTools = [][]any{{"Bash", 400.0, 0.0}, {"Grep", 300.0, 0.0}, {"Read", 200.0, 0.0}}

func nodeLessCompactTurn(t *testing.T, mut func(*nodebridge.TurnPrepareResponse)) (*turn, *downNodeBridge, *downNodeHub, *[]float64) {
	t.Helper()
	cw, outLimit := 100_000.0, 8_000.0
	tools := nodeLessOverheadTools
	initial := []string{"Bash", "Grep"}
	rem := newOverheadModel(&nodebridge.CompactOverhead{SystemPromptTokens: 1200, Tools: &tools}).tokens(initial)
	p := &nodebridge.TurnPrepareResponse{TurnID: "tu", ThreadID: "th", ProviderID: "p", ModelID: "m", NodeLess: true,
		AutoCompactSettings: json.RawMessage(`{"enabled":true,"threshold":50,"keepRecentMessages":4}`),
		ContextWindow:       &cw, CompactOutputLimit: &outLimit, HasSummaryModel: true, CompactSummaryInGo: true,
		CompactOverhead:    &nodebridge.CompactOverhead{SystemPromptTokens: 1200, Remembered: &rem, Tools: &tools},
		InitialActiveTools: &initial, CompactionArchive: &nodebridge.CompactionArchive{}}
	if mut != nil {
		mut(p)
	}
	b := &downNodeBridge{noNodeBridge: noNodeBridge{t}}
	hub := &downNodeHub{}
	var remembered []float64
	r := &Runner{Bridge: b, Threads: hub,
		RememberOverhead: func(_ context.Context, threadID string, tokens float64) error {
			remembered = append(remembered, tokens)
			return nil
		},
		Model: func(*nodebridge.TurnPrepareResponse, providerutils.FetchFunc) (provider.LanguageModel, error) {
			return &summaryModel{replies: []summaryReply{{text: "## Summary\nturn model summary", finish: "stop"}}}, nil
		},
		UsageTracking: func(m provider.LanguageModel, _, _ string, _ *string) provider.LanguageModel { return m },
		Fetch:         http.DefaultClient.Do,
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &turn{r: r, p: p, ctx: ctx, cancel: cancel, storageID: "th--a"}, b, hub, &remembered
}

// longToolLoop is a turn's messages: a long run of tool calls after the user's ask.
func longToolLoop() []ai.ModelMessage {
	msgs := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "Refactor the parser and keep the tests green."}}}}
	for i := range 12 {
		msgs = append(msgs,
			ai.ModelMessage{Role: "assistant", Parts: []ai.ModelPart{{Type: "text", Text: fmt.Sprintf("Step %d: reading more of the parser. %s", i, strings.Repeat("analysis ", 300))}}},
			ai.ModelMessage{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: fmt.Sprintf("continue %d %s", i, strings.Repeat("output ", 300))}}})
	}
	return msgs
}

// overWindowStep is a step whose previous request measured 85% of the window (threshold 50%).
func overWindowStep(n int) ai.PrepareStepOptions {
	in := 85_000
	return ai.PrepareStepOptions{StepNumber: n, Steps: []*ai.StepResult{{Usage: ai.Usage{InputTokens: &in}}}}
}

// TestNodeLessCompactionOverheadMoved: Read was activated mid-turn, so the
// fixed overhead moved and the step remembers it. The thread row takes it;
// the frame no Node receives does not stop the compaction.
func TestNodeLessCompactionOverheadMoved(t *testing.T) {
	tt, b, hub, remembered := nodeLessCompactTurn(t, nil)
	c := tt.newCompaction(nil, nil)
	c.startCall()
	widened := []string{"Bash", "Grep", "Read"}
	out, _ := c.step(tt.ctx, overWindowStep(3), longToolLoop(), widened, func() {})
	if out == nil {
		t.Fatalf("the step over the threshold was not compacted (Node calls %d, frames %d, broadcasts %v)", b.compacts, hub.pushes, hub.types)
	}
	if b.compacts != 0 {
		t.Fatalf("%d /turn/compact calls for a Node-less turn", b.compacts)
	}
	want := c.overhead.tokens(widened)
	if len(*remembered) != 1 || (*remembered)[0] != want {
		t.Fatalf("remembered %v, want [%v]", *remembered, want)
	}
	if !slices.Contains(hub.types, "context_compacted") || !slices.Contains(hub.types, "context_usage_update") {
		t.Fatalf("broadcasts %v", hub.types)
	}
	// Step 4 reports the converged post-compaction usage (< 50k trigger),
	// clearing the convergence verification gate before context grows again.
	convergedIn := 20_000
	c.step(tt.ctx, ai.PrepareStepOptions{StepNumber: 4, Steps: []*ai.StepResult{{Usage: ai.Usage{InputTokens: &convergedIn}}}}, longToolLoop(), widened, func() {})
	// The overhead stays remembered: two steps on, nothing is written again.
	if out, _ = c.step(tt.ctx, overWindowStep(5), longToolLoop(), widened, func() {}); out == nil {
		t.Fatal("the next step over the threshold was not compacted")
	}
	if len(*remembered) != 1 || b.compacts != 0 {
		t.Fatalf("remembered %v, Node calls %d", *remembered, b.compacts)
	}
}

// TestNodeLessCompactionSummaryModel: settings.chat.autoCompact.summaryModel
// is not the turn's model. The summary is made on it (presendInGo's summary
// model), not asked of Node.
func TestNodeLessCompactionSummaryModel(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"cheap","choices":[{"index":0,"delta":{"role":"assistant","content":"## Summary\nsummary by the summary model"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"cheap","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`create table "providers" ("id" text primary key, "name" text, "api_key" text, "base_url" text, "custom_headers" text, "use_max_completion_tokens" integer, "is_response_api" integer, "api_format" text, "available_models" text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`insert into "providers" ("id","name","api_key","base_url") values (?,?,?,?)`, "sp", "Summary", "k", srv.URL+"/v1"); err != nil {
		t.Fatal(err)
	}

	tt, b, hub, _ := nodeLessCompactTurn(t, func(p *nodebridge.TurnPrepareResponse) { p.CompactSummaryInGo = false })
	tt.r.DB = func() *sql.DB { return db }
	tt.r.Model = func(*nodebridge.TurnPrepareResponse, providerutils.FetchFunc) (provider.LanguageModel, error) {
		t.Error("the turn's model made the summary")
		return nil, errors.New("not the summary model")
	}
	tt.keepSummaryModel(json.RawMessage(`{"decide":{},"summary":{"providerId":"sp","modelId":"cheap","provider":{"id":"sp","type":"custom","enabled":true,"hasCustomHeaders":false}},"archive":{"root":"","enabled":false},"model":"p:m"}`))
	c := tt.newCompaction(nil, nil)
	c.startCall()
	out, _ := c.step(tt.ctx, overWindowStep(3), longToolLoop(), []string{"Bash", "Grep"}, func() {})
	if out == nil {
		t.Fatalf("the step over the threshold was not compacted (Node calls %d, broadcasts %v)", b.compacts, hub.types)
	}
	if b.compacts != 0 {
		t.Fatalf("%d /turn/compact calls for a Node-less turn", b.compacts)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) == 0 || !strings.Contains(bodies[0], `"model":"cheap"`) {
		t.Fatalf("summary requests %v", bodies)
	}
	found := false
	for _, m := range out {
		found = found || strings.Contains(m.Content, "summary by the summary model")
		for _, p := range m.Parts {
			found = found || strings.Contains(p.Text, "summary by the summary model")
		}
	}
	if !found {
		t.Fatalf("none of the %d compacted messages carries the summary", len(out))
	}
}

// TestNodeLessCompactionSummarizerGate: no summary model kept, no summary.
func TestNodeLessCompactionSummarizerGate(t *testing.T) {
	tt, _, _, _ := nodeLessCompactTurn(t, func(p *nodebridge.TurnPrepareResponse) { p.CompactSummaryInGo = false })
	if tt.compactionSummarizer(nil) != nil {
		t.Fatal("a summarizer with no summary model")
	}
	tt.keepSummaryModel(json.RawMessage(`{"summary":{"providerId":"sp","modelId":"cheap","provider":{"id":"sp","type":"custom","enabled":true}}}`))
	if tt.compactionSummarizer(nil) == nil {
		t.Fatal("no summarizer for the kept summary model")
	}
	tt.p.NodeLess = false // Node holds the turn: Node makes the call
	if tt.compactionSummarizer(nil) != nil {
		t.Fatal("a Node-held turn's summary model is Node's")
	}
}
