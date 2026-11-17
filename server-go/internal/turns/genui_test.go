package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// getGuidelines' outputs, as Node wrote them into the fixture.
func TestGenUIGuidelines(t *testing.T) {
	var f struct {
		Cases []struct {
			Modules []string `json:"modules"`
			Output  string   `json:"output"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(genUIGuidelinesJSON, &f); err != nil || len(f.Cases) == 0 {
		t.Fatalf("fixture: %v", err)
	}
	for _, c := range f.Cases {
		if got := genUIGuidelinesFor(c.Modules); got != c.Output {
			t.Errorf("%v: guidelines differ (%d vs %d bytes)", c.Modules, len(got), len(c.Output))
		}
	}
}

func TestGenUIRun(t *testing.T) {
	decode := func(s string) any {
		v, err := jsjson.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ kind, in, out string }{
		{"AttemptCompletion", `{"result":"done","command":"x"}`, `{"success":true,"result":"done"}`},
		{"widgetRenderer", `{"title":"a","description":"b","html":"<p>"}`, `{"rendered":true}`},
		{"pieChart", `{"title":"a","description":"b","data":[{"label":"x","value":-0}]}`, `{"rendered":true}`},
		{"barChart", `{"title":"a","description":"b","data":[]}`, `{"rendered":true}`},
	} {
		in, ok := nativeValidate(c.kind, decode(c.in))
		if !ok {
			t.Fatalf("%s: input refused", c.kind)
		}
		out, err := genUIRun(c.kind, in)
		if err != nil || jsjson.MarshalString(out) != c.out {
			t.Errorf("%s: %s %v", c.kind, jsjson.MarshalString(out), err)
		}
	}
	in, ok := nativeValidate("widgetReadme", decode(`{"modules":["chart","chart"]}`))
	if !ok {
		t.Fatal("widgetReadme input refused")
	}
	out, _ := genUIRun("widgetReadme", in)
	if g, _ := out.(*jsjson.Object).Get("guidelines"); g != genUIGuidelinesFor([]string{"chart"}) {
		t.Error("widgetReadme: a repeated module was not deduplicated")
	}
	if _, ok := nativeValidate("widgetReadme", decode(`{"modules":["nope"]}`)); ok {
		t.Error("an unknown module passed the enum")
	}
}
