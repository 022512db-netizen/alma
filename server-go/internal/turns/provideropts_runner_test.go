package turns

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestApplyProviderOptionsInGo: every golden request Go answers, deferred to
// the runner, leaves Node's providerOptions and usesNativeContextManagement
// on the prepared turn; a fallback request is a bad turn_run.
func TestApplyProviderOptionsInGo(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "provider_options_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name     string          `json:"name"`
		Fallback bool            `json:"fallback"`
		Req      json.RawMessage `json:"req"`
		Result   json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		p := nodebridge.TurnPrepareResponse{TurnID: "t", ProviderOptionsInGo: row.Req}
		err := applyProviderOptionsInGo(&p)
		if row.Fallback {
			if err == nil {
				t.Errorf("%s: a fallback request was applied", row.Name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", row.Name, err)
			continue
		}
		var want struct {
			ProviderOptions json.RawMessage `json:"providerOptions"`
			Native          bool            `json:"usesNativeContextManagement"`
		}
		if err := json.Unmarshal(row.Result, &want); err != nil {
			t.Fatal(err)
		}
		wantPO, err := jsjson.Normalize(want.ProviderOptions)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(p.ProviderOptions, wantPO) || p.UsesNativeContextManagement != want.Native {
			t.Errorf("%s\n got %s native=%t\nwant %s native=%t", row.Name, p.ProviderOptions, p.UsesNativeContextManagement, wantPO, want.Native)
		}
		if !p.StripStatelessInGo || p.ProviderOptionsInGo != nil {
			t.Errorf("%s: strip=%t input left=%t", row.Name, p.StripStatelessInGo, p.ProviderOptionsInGo != nil)
		}
	}
}

func TestProviderOptionsInRunnerChildEnv(t *testing.T) {
	env := []string{"A=1", ProviderOptionsInRunnerEnv + "=stale"}
	if got := ProviderOptionsInRunnerChildEnv(env, true); len(got) != 2 || got[1] != ProviderOptionsInRunnerEnv+"=1" {
		t.Fatalf("go turns: %v", got)
	}
	if got := ProviderOptionsInRunnerChildEnv(env, false); len(got) != 1 {
		t.Fatalf("no go turns: %v", got)
	}
	t.Setenv("ALMA_NODE_GEN_PROVIDER_OPTIONS", "1")
	if got := ProviderOptionsInRunnerChildEnv(env, true); len(got) != 1 {
		t.Fatalf("kill switch: %v", got)
	}
}
