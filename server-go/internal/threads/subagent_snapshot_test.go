package threads

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/genreg"
)

func TestSnapshotFrameIncludesLiveSubagents(t *testing.T) {
	reg := &genreg.Registry{}
	svc := &Service{ctl: &Controls{Gen: reg}}

	// Empty subagents: omitted from frame so existing wire format is unchanged.
	nodeEmpty := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[]}}`
	if got := string(svc.snapshotFrame("c1", nodeEmpty)); got != nodeEmpty {
		t.Fatalf("empty snapshot = %s, want %s", got, nodeEmpty)
	}

	// Go live subagents are merged when present.
	svc.LiveSubagents = func() []string { return []string{"t-bg-go"} }
	wantGo := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[],"subagents":["t-bg-go"]}}`
	if got := string(svc.snapshotFrame("c2", nodeEmpty)); got != wantGo {
		t.Fatalf("go subagent snapshot = %s, want %s", got, wantGo)
	}

	// Both Node and Go live subagents merge without duplicates.
	nodeWithSub := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[],"subagents":["t-bg-node"]}}`
	wantMerged := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[],"subagents":["t-bg-node","t-bg-go"]}}`
	if got := string(svc.snapshotFrame("c3", nodeWithSub)); got != wantMerged {
		t.Fatalf("merged subagent snapshot = %s, want %s", got, wantMerged)
	}

	// localSnapshot includes subagents only when non-empty.
	svc.LiveSubagents = nil
	if got := string(svc.localSnapshot()); got != nodeEmpty {
		t.Fatalf("localSnapshot empty = %s, want %s", got, nodeEmpty)
	}
	svc.LiveSubagents = func() []string { return []string{"t-bg-1"} }
	wantLocal := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[],"subagents":["t-bg-1"]}}`
	if got := string(svc.localSnapshot()); got != wantLocal {
		t.Fatalf("localSnapshot with subagent = %s, want %s", got, wantLocal)
	}
}
