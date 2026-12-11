package turns

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// G337: a replayed tool call whose input is not an object gets one
// (modelMessageSanitizer.ts toolCallInputObject, b17c133f2): a string
// holding an object is that object, anything else {}; an object stays.
func TestG337ToolCallInputObject(t *testing.T) {
	obj := jsjson.Obj("path", "a.txt")
	cases := []struct {
		name string
		in   any
		want string // "" = kept as it was
	}{
		{"object", obj, ""},
		{"map", map[string]any{"k": 1.0}, ""},
		{"raw object", json.RawMessage(`{"k":1}`), ""},
		{"nil", nil, "{}"},
		{"undefined", jsjson.Undefined, "{}"},
		{"string object", `{"path":"b.txt"}`, `{"path":"b.txt"}`},
		{"string text", "ls -la", "{}"},
		{"string array", `[1,2]`, "{}"},
		{"truncated", `{"path":"b`, "{}"},
		{"raw string object", json.RawMessage(`"{\"q\":1}"`), `{"q":1}`},
		{"raw string text", json.RawMessage(`"pwd"`), "{}"},
		{"array", []any{"x"}, "{}"},
		{"number", 3.0, "{}"},
	}
	for _, c := range cases {
		msgs := sanitizeModelMessages([]ai.ModelMessage{{Role: "assistant", Parts: []ai.ModelPart{
			{Type: "text", Text: "hi"},
			{Type: "tool-call", ToolCallID: "c1", ToolName: "Read", Input: c.in},
		}}})
		got := msgs[0].Parts[1].Input
		if c.want == "" {
			if jsjson.MarshalString(got) != jsjson.MarshalString(c.in) {
				t.Errorf("%s: changed to %s", c.name, jsjson.MarshalString(got))
			}
			continue
		}
		if s := jsjson.MarshalString(got); s != c.want {
			t.Errorf("%s: %s, want %s", c.name, s, c.want)
		}
	}
}
