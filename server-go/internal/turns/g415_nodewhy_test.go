package turns

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G415: each hand-off's why, and the wake that carries it.
func TestG415NodeWhyOf(t *testing.T) {
	for err, want := range map[error]string{
		fallbackBecause("background shell"):                         "background shell",
		gateNodeBecause("subagent"):                                 "subagent",
		fallbackBecause("gate: tool model: unported request: http"): "gate: tool model: unported request: http",
		ToolTextNodeBecause("plugin provider"):                      "tool model: plugin provider",
		ToolTextNodeBecause(""):                                     "tool model",
		errNativeFallback:                                           "",
		errors.New("x"):                                             "",
	} {
		if got := nodeWhyOf(err); got != want {
			t.Errorf("nodeWhyOf(%v) = %q, want %q", err, got, want)
		}
	}
	if !errors.Is(fallbackBecause("x"), errNativeFallback) || !errors.Is(gateNodeBecause("x"), errBashGateNode) ||
		!errors.Is(ToolTextNodeBecause("x"), ErrToolTextNode) || ToolTextNodeBecause("") != ErrToolTextNode {
		t.Error("the whys must keep their sentinels")
	}
}

func TestG415BashGateWhys(t *testing.T) {
	tr, _, root := newBashTestTurn(t)
	if _, err := tr.bashAnalyze(context.Background(), "echo İ", root); nodeWhyOf(err) != "dotted capital I" || !errors.Is(err, errBashGateNode) {
		t.Errorf("İ: %v", err)
	}
	if _, err := tr.bashAnalyze(context.Background(), "frobnicate --all", root); nodeWhyOf(err) != "no tool model service" {
		t.Errorf("no ToolText: %v", err)
	}
}

func TestG415WakeSaysWhy(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	sb := &shellBridge{noNodeBridge: noNodeBridge{t}}
	tr.r.Bridge = sb
	var needs []string
	tr.r.NeedNode = func(_ context.Context, why string) error { needs = append(needs, why); return nil }
	tr.p.ToolShell = &nodebridge.TurnToolShell{ThreadID: "th", Model: "p:m", MessageStorageID: "th--a"}
	tr.p.NativeTools = nil

	def := nodebridge.TurnTool{Name: "Bash", Native: &nodebridge.TurnNativeTool{Kind: "Bash"}}
	if _, handled, _ := tr.execNative(def, jsjson.Obj("command", "ls"), ai.ToolExecutionOptions{ToolCallID: "c1"}); handled {
		t.Fatal("no native tools: Go took it")
	}
	tr.noteNodeWhy("c1", "later") // the first note stays
	b := tr.bridge()
	ctx := context.Background()
	for _, id := range []string{"c1", "c1", ""} {
		if _, err := b.TurnTool(ctx, nodebridge.TurnToolRequest{TurnID: "tu", ToolCallID: id, ToolName: "Bash"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(needs, ","); got != "go turn tool Bash (no native tools),go turn tool Bash,go turn tool Bash" {
		t.Fatal(got)
	}
}
