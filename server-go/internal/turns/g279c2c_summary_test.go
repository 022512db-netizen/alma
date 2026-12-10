package turns

import (
	"encoding/json"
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
