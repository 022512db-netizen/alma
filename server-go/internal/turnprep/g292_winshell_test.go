package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G292: on Windows the prompt body carries Go's shell fact; without one it
// is not built.
func TestG292PromptBodyWinShell(t *testing.T) {
	sec := map[string]bool{"prompt": true}
	sh := jsonx.NewObject()
	sh.Set("type", "bash")
	sh.Set("path", `C:\Program Files\Git\bin\bash.exe`)
	sh.Set("pwsh", false)
	b := PromptBodies(EnteredSend{Model: "p:m"}, BodyInputs{ThreadID: "t1", Windows: true, WinShell: sh, Workspace: &WorkspaceInputs{}, Sections: sec, NowMs: float64(1700000000123)})
	want := `{"threadId":"t1","workspacePath":"","workspaceHostId":"","nowMs":1700000000123,"crewCatalog":null,"shell":{"type":"bash","path":"C:\\Program Files\\Git\\bin\\bash.exe","pwsh":false},"headless":false,"acp":false}`
	if o := CompareBody("t1", "prompt", b["prompt"], bodyObj(t, want)); !o.Agrees {
		t.Errorf("prompt: %+v", o)
	}
	b = PromptBodies(EnteredSend{Model: "p:m"}, BodyInputs{ThreadID: "t1", Windows: true, WinShellWhy: "settings unreadable", Workspace: &WorkspaceInputs{}, Sections: sec})
	if b["prompt"].Why != "settings unreadable" {
		t.Errorf("no shell: %+v", b["prompt"])
	}
	b = PromptBodies(EnteredSend{Model: "p:m"}, BodyInputs{ThreadID: "t1", Windows: true, Workspace: &WorkspaceInputs{}, Sections: sec})
	if b["prompt"].Why != "the shell fact on Windows" {
		t.Errorf("no shell, no why: %+v", b["prompt"])
	}
}
