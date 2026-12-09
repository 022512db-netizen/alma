package turns

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestG35MCPValidate: for each input in testdata/g35_mcp.json (the AI SDK's
// parse against getMCPToolSet's zod, electron/mcp-turn-defs.golden.test.ts),
// Go's parse never accepts what zod rejects, and what it accepts comes out as
// zod's output. It defers (to Node) only on a __proto__ key. A refused
// input's error text (cause) is zod's word for word.
func TestG35MCPValidate(t *testing.T) {
	b, err := os.ReadFile("../server/testdata/g35_mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsjson.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	g := v.(*jsjson.Object)
	schemas := map[string]any{}
	for _, d := range g35Val(g, "defs").([]any) {
		o := d.(*jsjson.Object)
		s, _ := o.Get("inputSchema")
		schemas[o.GetString("name")] = s
	}
	cases, _ := g35Val(g, "cases").([]any)
	if len(cases) < 20 {
		t.Fatalf("fixture has %d cases", len(cases))
	}
	for _, c := range cases {
		o := c.(*jsjson.Object)
		name, input := o.GetString("tool"), o.GetString("input")
		ok, _ := g35Val(o, "ok").(bool)
		z, compiled := compileMCPSchema(schemas[name])
		if !compiled {
			t.Fatalf("%s: schema not compiled: %s", name, jsjson.MarshalString(schemas[name]))
		}
		in, err := jsjson.DecodeString(input)
		if err != nil {
			t.Fatalf("%s %s: %v", name, input, err)
		}
		out, gok := z.parse(in)
		// G166: a refused input's error text is zod's.
		cause, issued := z.issues(in)
		if want, has := o.Get("cause"); has {
			if !issued {
				t.Errorf("%s %s: Go left the error text to Node", name, input)
			} else if cause != want {
				t.Errorf("%s %s: error text\n got %s\nwant %s", name, input, cause, want)
			}
		} else if issued {
			t.Errorf("%s %s: no zod issues, Go wrote %s", name, input, cause)
		}
		switch {
		case !ok && gok:
			t.Errorf("%s %s: zod rejects, Go accepts %s", name, input, jsjson.MarshalString(out))
		case ok && !gok:
			if !strings.Contains(input, "__proto__") {
				t.Errorf("%s %s: zod accepts, Go defers", name, input)
			}
		case ok:
			if g, w := jsjson.MarshalString(out), o.GetString("out"); g != w {
				t.Errorf("%s %s:\n got %s\nwant %s", name, input, g, w)
			}
		}
	}
}

// TestG35MCPSchemaCompile: a schema outside the zod round trip's vocabulary
// is not compiled (the input check stays the AI SDK's in Node).
func TestG35MCPSchemaCompile(t *testing.T) {
	const int53 = `"minimum":-9007199254740991,"maximum":9007199254740991`
	for _, c := range []struct {
		schema string
		ok     bool
	}{
		{`{"type":"object","properties":{},"additionalProperties":false}`, true},
		{`{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"i":{"type":"integer",` + int53 + `}},"required":["i"],"additionalProperties":false}`, true},
		{`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{},"additionalProperties":false}`, false},
		{`{"type":"object","properties":{}}`, false},
		{`{"type":"object","properties":{"i":{"type":"integer"}},"additionalProperties":false}`, false},
		{`{"type":"object","properties":{"s":{"type":"string","minLength":1}},"additionalProperties":false}`, false},
		{`{"type":"object","properties":{"x":{}},"required":["y"],"additionalProperties":false}`, false},
		{`{"type":"object","properties":{"__proto__":{}},"additionalProperties":false}`, false},
		{`{"type":"string"}`, false},
		{`{"type":"object","propertyNames":{"type":"string"},"additionalProperties":false,"required":[]}`, false},
		{`{"type":"object","properties":{"r":{"type":"object","propertyNames":{"type":"string"},"additionalProperties":false,"required":[]}},"additionalProperties":false}`, true},
		{`{"type":"object","properties":{"r":{"type":"object","propertyNames":{"type":"string"},"additionalProperties":false,"required":["a"]}},"additionalProperties":false}`, false},
		{`{"type":"object","properties":{"a":{"type":"array"}},"additionalProperties":false}`, false},
		{`{"type":"object","properties":{"e":{"type":"string","enum":[1]}},"additionalProperties":false}`, false},
	} {
		v, err := jsjson.DecodeString(c.schema)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := compileMCPSchema(v); ok != c.ok {
			t.Errorf("%s: compiled %v, want %v", c.schema, ok, c.ok)
		}
	}
}

func g35Val(o *jsjson.Object, k string) any { v, _ := o.Get(k); return v }

// TestG35HistoryMCPOutput: a replayed result of an MCP tool in MCPTools goes
// through getMCPToolSet's toModelOutput; without it, the SDK's default.
func TestG35HistoryMCPOutput(t *testing.T) {
	msg := json.RawMessage(`{"id":"a","role":"assistant","parts":[{"type":"tool-srv__echo","toolCallId":"c1","state":"output-available",` +
		`"input":{},"output":{"content":[{"type":"text","text":"hi"},{"type":"text","text":"there"}]}}]}`)
	conv := func(mcp []string) string {
		t.Helper()
		out, err := ConvertHistory(&TurnHistoryRequest{Messages: []json.RawMessage{msg}, ReadTools: []string{}, MCPTools: mcp})
		if err != nil {
			t.Fatal(err)
		}
		return jsjson.MarshalString(out)
	}
	want := jsjson.MarshalString(mcpModelOutput(jsjson.Obj("content", []any{jsjson.Obj("type", "text", "text", "hi"), jsjson.Obj("type", "text", "text", "there")})))
	if got := conv([]string{"srv__echo"}); !strings.Contains(got, want) {
		t.Fatalf("mcp: %s\nwant it to hold %s", got, want)
	}
	if got := conv(nil); strings.Contains(got, want) || !strings.Contains(got, `"type":"json"`) {
		t.Fatalf("default: %s", got)
	}
}
