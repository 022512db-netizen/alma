package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// Same cases as electron/tools/taskHandoffPrompt.test.ts (Discord: jujuxia, #786).
func TestTaskPromptWithHandoff(t *testing.T) {
	obj := func(s string) *jsjson.Object {
		v, err := jsjson.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return v.(*jsjson.Object)
	}
	got := taskPromptWithHandoff("Check the ledger.", obj(`{"goal":" G1 ","context":["C1"," ","C2"],"constraints":"[\"K1\"]","deliverable":"D1","acceptanceCriteria":["A1"],"artifactRefs":["/tmp/x.md"],"writeBack":"summary"}`))
	want := "Check the ledger.\n\n<handoff>\nGoal: G1\nContext:\n- C1\n- C2\nConstraints:\n- K1\nDeliverable: D1\nAcceptance criteria:\n- A1\nArtifacts to inspect:\n- /tmp/x.md\nWrite back as: summary\n</handoff>"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	for _, h := range []*jsjson.Object{nil, obj(`{"context":[],"goal":" "}`), obj(`{"harness":{"enabled":false}}`)} {
		if got := taskPromptWithHandoff("p", h); got != "p" {
			t.Errorf("an empty handoff changed the prompt: %q", got)
		}
	}
	if got := taskHandoffText(obj(`{"constraints":"read only"}`)); got != "<handoff>\nConstraints:\n- read only\n</handoff>" {
		t.Errorf("a lone string: %q", got)
	}
}
