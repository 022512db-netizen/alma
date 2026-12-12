package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func TestG416CoerceJSON(t *testing.T) {
	for in, want := range map[string]string{
		"  {\"a\":[1]}\n": `{"a":[1]}`,
		"[\"x\"]":         `["x"]`,
		"{a:1}":           `"{a:1}"`,
		"x [1]":           `"x [1]"`,
		"[1] x":           `"[1] x"`,
		"":                `""`,
	} {
		if got := jsjson.MarshalString(coerceJSON(in)); got != want {
			t.Errorf("coerceJSON(%q) = %s, want %s", in, got, want)
		}
	}
	if coerceJSON(3.0) != 3.0 || coerceJSON(nil) != nil {
		t.Error("a non-string is left as it is")
	}
}

// A Task call with a handoff no longer goes to Node to be validated.
func TestG416TaskHandoffInGo(t *testing.T) {
	in := jsjson.Obj("description", "abc", "prompt", "p", "handoff", `{"harness":{"enabled":true,"x":1},"goal":"g"}`)
	out, ok := nativeValidate("Task", in)
	if !ok || jsjson.MarshalString(out) != `{"description":"abc","prompt":"p","handoff":{"goal":"g","harness":{"enabled":true}}}` {
		t.Fatalf("harness: %v %s", ok, jsjson.MarshalString(out))
	}
	if !taskHarnessEnabled(in) || taskHarnessEnabled(jsjson.Obj("handoff", jsjson.Obj("harness", jsjson.Obj("enabled", "true")))) {
		t.Error("taskHarnessEnabled")
	}
	s, ok := nativeIssues("Task", jsjson.Obj("description", "abc", "prompt", "p", "handoff", jsjson.Obj()))
	if !ok || !strings.Contains(s, taskRefineMessage) {
		t.Errorf("no agent, no harness: %v %s", ok, s)
	}
}
