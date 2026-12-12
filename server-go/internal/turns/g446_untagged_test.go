package turns

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G446: a call Go was never given, or given under another kind, says so
// in the wake.
func TestG446UntaggedWhy(t *testing.T) {
	tr := nodeLessTurn(t, nil, "")
	tr.r.Bridge = &shellBridge{noNodeBridge: noNodeBridge{t}}
	var needs []string
	tr.r.NeedNode = func(_ context.Context, why string) error { needs = append(needs, why); return nil }
	tr.p.ToolShell = &nodebridge.TurnToolShell{ThreadID: "th", Model: "p:m", MessageStorageID: "th--a"}

	in := jsjson.Obj("code", "1")
	tr.tool(nodebridge.TurnTool{Name: "run_script", Type: "function"}).Execute(in, ai.ToolExecutionOptions{ToolCallID: "c1", Ctx: context.Background()})
	tr.p.NativeTools = &nodebridge.TurnNativeTools{}
	odd := nodebridge.TurnTool{Name: "run_script", Type: "function", Native: &nodebridge.TurnNativeTool{Kind: "Bash"}}
	if _, handled, _ := tr.execNative(odd, in, ai.ToolExecutionOptions{ToolCallID: "c2"}); handled {
		t.Fatal("a mismatched kind ran in Go")
	}
	if _, err := tr.bridge().TurnTool(context.Background(), nodebridge.TurnToolRequest{TurnID: "tu", ToolCallID: "c2", ToolName: "run_script"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(needs, ","); got != "go turn tool run_script (not tagged native),go turn tool run_script (native kind mismatch)" {
		t.Fatal(got)
	}
}
