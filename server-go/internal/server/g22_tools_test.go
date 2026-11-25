package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG22MCPToolSchema(t *testing.T) {
	const in = `{"inputSchema":{"type":"object","properties":{
		"s":{"type":"string","description":"a string"},"plain":{"type":"string"},
		"e":{"type":"string","enum":["a","b"],"description":"dropped"},
		"n":{"type":"number","description":"a number"},"i":{"type":"integer"},
		"b":{"type":"boolean","description":"dropped"},"z":{"type":"null"},
		"list":{"type":"array","items":{"type":"object","properties":{"k":{"type":"string"}},"required":["k"]}},
		"anyList":{"type":"array"},
		"obj":{"type":"object","properties":{"deep":{"type":"integer","description":"deep"}}},
		"bag":{"type":"object"},"untyped":{"description":"no type"},"odd":{"type":"date"},
		"1":{"type":"string"}},
		"required":["s","list","missing"]}}`
	const int53 = `"minimum":-9007199254740991,"maximum":9007199254740991`
	const want = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{` +
		`"1":{"type":"string"},"s":{"type":"string","description":"a string"},"plain":{"type":"string"},` +
		`"e":{"type":"string","enum":["a","b"]},"n":{"type":"number","description":"a number"},` +
		`"i":{"type":"integer",` + int53 + `},"b":{"type":"boolean"},"z":{"type":"null"},` +
		`"list":{"type":"array","items":{"type":"object","properties":{"k":{"type":"string"}},"required":["k"],"additionalProperties":false}},` +
		`"anyList":{"type":"array","items":{}},` +
		`"obj":{"type":"object","properties":{"deep":{"type":"integer",` + int53 + `,"description":"deep"}},"additionalProperties":false,"required":[]},` +
		`"bag":{"type":"object","propertyNames":{"type":"string"},"additionalProperties":false,"required":[]},` +
		`"untyped":{},"odd":{}},"required":["s","list"],"additionalProperties":false}`
	v, err := jsonx.Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := mcpToolSchema(v.(*jsonx.Object))
	if !ok {
		t.Fatal("deferred")
	}
	if s := jsonx.MarshalString(got); s != want {
		t.Fatalf("schema\n got %s\nwant %s", s, want)
	}
	for _, bad := range []string{
		`{"inputSchema":{"type":"object","properties":{"e":{"type":"string","enum":[]}}}}`,
		`{"inputSchema":{"type":"object","properties":{"e":{"type":"string","enum":["a","a"]}}}}`,
		`{"inputSchema":{"type":"object","properties":{"x":{"type":"string"}},"required":"x"}}`,
		`{"inputSchema":{"type":"object","properties":{"x":{"type":"string"}},"required":[1]}}`,
		`{"inputSchema":{"type":"object","properties":[{"type":"string"}]}}`,
		`{"inputSchema":"x"}`,
		`{}`,
	} {
		v, err := jsonx.Parse([]byte(bad))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := mcpToolSchema(v.(*jsonx.Object)); ok {
			t.Errorf("%s: Go answered", bad)
		}
	}
	read := jsonx.MarshalString(mcpReadResourceSchema())
	if read != `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"server_name":{"type":"string","description":"Name of the MCP server providing the resource"},"uri":{"type":"string","description":"URI of the resource to read (from mcp_list_resources)"}},"required":["server_name","uri"],"additionalProperties":false}` {
		t.Fatalf("mcp_read_resource %s", read)
	}
	if list := jsonx.MarshalString(mcpListResourcesSchema()); list != `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","properties":{"server_name":{"description":"Filter by specific MCP server name. Omit to list resources from all servers.","type":"string"}},"additionalProperties":false,"required":[]}` {
		t.Fatalf("mcp_list_resources %s", list)
	}
}
