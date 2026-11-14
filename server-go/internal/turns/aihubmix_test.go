package turns

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func TestAihubmixBase(t *testing.T) {
	for in, want := range map[string]string{
		"":                          aihubmixOpenAIBaseURL,
		" https://aihubmix.com ":    aihubmixOpenAIBaseURL,
		"https://aihubmix.com/v1//": aihubmixOpenAIBaseURL,
		"https://gw.test/v1/":       "https://gw.test/v1",
	} {
		if got := aihubmixBase(in); got != want {
			t.Errorf("aihubmixBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRemoveOrphanedToolChoice(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"tools":[],"tool_choice":"auto"}`, `{"tools":[]}`},
		{`{"tools":[],"tool_choice":""}`, `{"tools":[],"tool_choice":""}`},
		{`{"tools":[{"type":"function"}],"tool_choice":"auto"}`, `{"tools":[{"type":"function"}],"tool_choice":"auto"}`},
		{`{"tool_choice":"auto"}`, `{"tool_choice":"auto"}`},
	} {
		o := jsjson.NewObject()
		if err := o.UnmarshalJSON([]byte(c.in)); err != nil {
			t.Fatal(err)
		}
		b, _ := removeOrphanedToolChoice(o).MarshalJSON()
		if string(b) != c.want {
			t.Errorf("%s → %s, want %s", c.in, b, c.want)
		}
	}
}
