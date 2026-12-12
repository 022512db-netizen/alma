package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G460: a shell Go does not hold is answered here while no Node process
// exists, and stays Node's while one does.
func TestG460ShellNotFound(t *testing.T) {
	tr, _, _ := newBashTestTurn(t)
	call := func(kind, key string) (any, bool, error) {
		in := jsjson.NewObject()
		in.Set(key, "bash_9")
		return tr.execNative(nodebridge.TurnTool{Name: kind, Native: &nodebridge.TurnNativeTool{Kind: kind}}, in,
			ai.ToolExecutionOptions{ToolCallID: "c_" + kind, Ctx: tr.ctx})
	}
	for _, idle := range []func() bool{nil, func() bool { return false }} {
		tr.r.NodeIdle = idle
		for _, c := range [][2]string{{"BashOutput", "bash_id"}, {"KillShell", "shell_id"}} {
			if _, handled, _ := call(c[0], c[1]); handled {
				t.Fatalf("%s handled with Node up", c[0])
			}
			if why := tr.takeNodeWhy("c_" + c[0]); why != " (shell not Go's)" {
				t.Fatalf("%s why %q", c[0], why)
			}
		}
	}
	tr.r.NodeIdle = func() bool { return true }
	_, handled, err := call("BashOutput", "bash_id")
	if !handled || err == nil || err.Error() != "Background shell bash_9 not found. Recent shells:\n" {
		t.Fatalf("BashOutput: %v %v", handled, err)
	}
	out, handled, err := call("KillShell", "shell_id")
	if !handled || err != nil || jsjson.MarshalString(out) != `{"shell_id":"bash_9","killed":false,"signal":null}` {
		t.Fatalf("KillShell: %v %v %s", handled, err, jsjson.MarshalString(out))
	}
}
