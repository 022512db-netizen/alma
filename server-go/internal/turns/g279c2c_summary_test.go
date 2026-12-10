package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// summaryACP is a fakeACP that also makes ACP summary models.
type summaryACP struct {
	fakeACP
	got []string
}

func (h *summaryACP) SummaryModel(threadID, providerID, modelID string, a *nodebridge.TurnACP) provider.LanguageModel {
	h.got = append(h.got, threadID+"|"+providerID+"|"+modelID+"|"+a.Config.Cwd)
	return acpModel{&h.fakeACP}
}

// TestG279c2cSummaryModelFor: a summary block carrying an ACP session
// config is the Go ACP host's summary model; without that host it is no
// model Go can make.
func TestG279c2cSummaryModelFor(t *testing.T) {
	var sm TurnStartSummaryModel
	if err := json.Unmarshal([]byte(`{"providerId":"a","modelId":"opus","provider":{"id":"a","type":"acp"},"acp":{"config":{"command":"claude-code-acp","cwd":"/w"},"acpCommand":"claude-code-acp"}}`), &sm); err != nil {
		t.Fatal(err)
	}
	h := &summaryACP{}
	r := &Runner{ACP: func() ACPHost { return h }}
	m, err := r.summaryModelFor("th", &sm)
	if err != nil || m.Provider() != "acp" || len(h.got) != 1 || h.got[0] != "th|a|opus|/w" {
		t.Fatalf("%v %v", err, h.got)
	}
	// A host without summary models, and none at all.
	r.ACP = func() ACPHost { return &fakeACP{} }
	if _, err = r.summaryModelFor("th", &sm); err == nil {
		t.Fatal("a host without SummaryModel")
	}
	r.ACP = func() ACPHost { return nil }
	if _, err = r.summaryModelFor("th", &sm); err == nil {
		t.Fatal("no host")
	}
	r.ACP = nil
	if _, err = r.summaryModelFor("th", &sm); err == nil {
		t.Fatal("no host func")
	}
}

// TestG279c2cLentACPSummary: a compaction whose summary model Node lent is
// the Go ACP host's when it is an ACP provider's (the manual route's
// project is the thread's); another lent model, or a why, stays Node's.
func TestG279c2cLentACPSummary(t *testing.T) {
	h := &summaryACP{fakeACP: fakeACP{script: []string{"## sum"}}}
	var nodeCalls int
	var asked []string
	why := ""
	r := &Runner{
		ACP: func() ACPHost { return h },
		NodeSummary: func(context.Context, string, string, string, string, string) (string, error) {
			nodeCalls++
			return "## node", nil
		},
		UsageTracking: func(m provider.LanguageModel, _, _ string, _ *string) provider.LanguageModel { return m },
		ACPSummary: func(_ context.Context, threadID, providerID, modelID string, threadWorkspace bool) (*nodebridge.TurnACP, string) {
			asked = append(asked, threadID+"|"+providerID+"|"+modelID+"|"+map[bool]string{true: "thread", false: "turn"}[threadWorkspace])
			if why != "" {
				return nil, why
			}
			if providerID != "plugin:p:sum" {
				return nil, ""
			}
			return &nodebridge.TurnACP{Config: nodebridge.TurnACPConfig{Command: "a", Cwd: "/w"}, AcpCommand: "a"}, ""
		},
	}
	run := func(prefix string) *UICompactResult {
		t.Helper()
		ui, sum, ok := r.planCompactInput("t1", c9Input("s7"), prefix)
		if !ok {
			t.Fatal("not planned")
		}
		pl, err := planUICompaction(ui)
		if err != nil {
			t.Fatal(err)
		}
		return pl.run(context.Background(), sum)
	}
	if res := run("[ManualCompact]"); !res.Success || !strings.Contains(res.Summary, "## sum") || nodeCalls != 0 {
		t.Fatalf("Go ACP: %+v node %d", res, nodeCalls)
	}
	if len(h.got) != 1 || h.got[0] != "t1|plugin:p:sum|m|/w" || asked[0] != "t1|plugin:p:sum|m|thread" {
		t.Fatalf("summary model %v asked %v", h.got, asked)
	}
	run("[AutoCompact]")
	if asked[1] != "t1|plugin:p:sum|m|turn" {
		t.Fatalf("turn workspace: %v", asked)
	}
	why = "ALMA_NODE_ACP_PREPARE=1"
	if res := run("[AutoCompact]"); !res.Success || !strings.Contains(res.Summary, "## node") || nodeCalls != 1 {
		t.Fatalf("why: %+v node %d", res, nodeCalls)
	}
	// Not an ACP provider: Node's model, as before.
	why = ""
	in := strings.Replace(string(c9Input("s7")), "plugin:p:sum", "plugin:q:x", 1)
	ui, sum, ok := r.planCompactInput("t1", []byte(in), "[AutoCompact]")
	if !ok {
		t.Fatal("plugin")
	}
	pl, _ := planUICompaction(ui)
	if res := pl.run(context.Background(), sum); !strings.Contains(res.Summary, "## node") || nodeCalls != 2 || len(h.got) != 2 {
		t.Fatalf("plugin: %+v node %d got %v", res, nodeCalls, h.got)
	}
}
