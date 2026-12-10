package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type deltaContractFile struct {
	Cases []deltaContractCase `json:"cases"`
}

type deltaContractCase struct {
	Name    string              `json:"name"`
	Initial Message             `json:"initial"`
	Steps   []deltaContractStep `json:"steps"`
	Expect  deltaContractExpect `json:"expect"`
}

type deltaContractStep struct {
	Op            string              `json:"op"`
	Deltas        []Delta             `json:"deltas"`
	Snapshot      Message             `json:"snapshot"`
	Authoritative bool                `json:"authoritative"`
	HasGap        *bool               `json:"hasGap"`
	PendingCount  *int                `json:"pendingCount"`
	Parts         []deltaContractPart `json:"parts"`
}

type deltaContractExpect struct {
	HasGap       *bool               `json:"hasGap"`
	PendingCount *int                `json:"pendingCount"`
	Parts        []deltaContractPart `json:"parts"`
}

type deltaContractPart struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	State      string `json:"state"`
	ToolCallID string `json:"toolCallId"`
}

func assertAccumulatorState(t *testing.T, label string, acc *Accumulator, hasGap *bool, pendingCount *int, want []deltaContractPart) {
	t.Helper()
	if hasGap != nil && acc.HasGap() != *hasGap {
		t.Fatalf("%s: HasGap() = %v, want %v", label, acc.HasGap(), *hasGap)
	}
	if pendingCount != nil && acc.PendingCount() != *pendingCount {
		t.Fatalf("%s: PendingCount() = %d, want %d", label, acc.PendingCount(), *pendingCount)
	}
	if want == nil {
		return
	}
	got := acc.Msg.Message.Parts
	if len(got) != len(want) {
		t.Fatalf("%s: len(parts) = %d, want %d (%+v)", label, len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Type != w.Type || g.Text != w.Text || g.State != w.State || g.ToolCallID != w.ToolCallID {
			t.Fatalf("%s: part[%d] = {type:%q text:%q state:%q toolCallId:%q}, want %+v",
				label, i, g.Type, g.Text, g.State, g.ToolCallID, w)
		}
	}
}

func TestDeltaAccumulatorSharedContract(t *testing.T) {
	path := filepath.Join("..", "..", "..", "shared", "lib", "__fixtures__", "deltaAccumulator.cases.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var suite deltaContractFile
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatalf("parse shared fixture: %v", err)
	}
	if len(suite.Cases) == 0 {
		t.Fatal("shared fixture contains no cases")
	}
	for _, tc := range suite.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			acc := NewAccumulator(tc.Initial)
			for i, step := range tc.Steps {
				switch step.Op {
				case "apply":
					acc.Apply(step.Deltas)
				case "reconcile":
					acc.ReconcileSnapshot(step.Snapshot, step.Authoritative)
				case "assert":
					assertAccumulatorState(t, "step", acc, step.HasGap, step.PendingCount, step.Parts)
				default:
					t.Fatalf("step %d: unknown op %q", i, step.Op)
				}
			}
			assertAccumulatorState(t, "final", acc, tc.Expect.HasGap, tc.Expect.PendingCount, tc.Expect.Parts)
		})
	}
}
