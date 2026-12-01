package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestGuideBody(t *testing.T) {
	ws := "/w"
	in := &GuideInputs{On: true, NowMs: float64(1700000000000), HostZone: "Asia/Shanghai", Workspace: &WorkspaceInputs{Path: &ws}, Artifacts: true}
	body := func(in *GuideInputs, why string) string {
		b := GuideBody(in, why)
		switch {
		case b.Why != "":
			return "why"
		case b.Absent:
			return "absent"
		}
		return string(jsonx.Marshal(b.Value))
	}
	if got, want := body(in, ""), `{"nowMs":1700000000000,"timeZone":"Asia/Shanghai","toolSearch":false,"acp":false,"artifacts":true,"workspacePath":"/w"}`; got != want {
		t.Fatalf("\n got  %s\n want %s", got, want)
	}
	// The sender's zone, when a string, beats the host's (even "").
	in.SentAtZone = "Europe/Paris"
	if got := body(in, ""); got != `{"nowMs":1700000000000,"timeZone":"Europe/Paris","toolSearch":false,"acp":false,"artifacts":true,"workspacePath":"/w"}` {
		t.Fatal(got)
	}
	in.SentAtZone, in.HostZone = "", ""
	if got := body(in, ""); got != `{"nowMs":1700000000000,"timeZone":"","toolSearch":false,"acp":false,"artifacts":true,"workspacePath":"/w"}` {
		t.Fatal(got)
	}
	in.SentAtZone = 3 // not a string: the host's, unknown here
	if got := body(in, ""); got != "why" {
		t.Fatal(got)
	}
	in.SentAtZone, in.HostZone, in.Workspace, in.Artifacts = nil, "UTC", &WorkspaceInputs{}, false
	if got := body(in, ""); got != `{"nowMs":1700000000000,"timeZone":"UTC","toolSearch":false,"acp":false,"artifacts":false,"workspacePath":""}` {
		t.Fatal(got)
	}
	in.Workspace = &WorkspaceInputs{Why: "x"}
	if got := body(in, ""); got != "why" {
		t.Fatal(got)
	}
	if got := body(in, "skills"); got != "why" {
		t.Fatal(got)
	}
	in.On = false
	in.Workspace = &WorkspaceInputs{}
	if got := body(in, ""); got != "absent" {
		t.Fatal(got)
	}
	if got := body(nil, ""); got != "absent" {
		t.Fatal(got)
	}
}
