package server

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// g35Golden is testdata/g35_mcp.json (electron/mcp-turn-defs.golden.test.ts).
func g35Golden(t *testing.T) (*mcpclient.Snapshot, []*jsonx.Object, []any) {
	t.Helper()
	b, err := os.ReadFile("testdata/g35_mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	g := v.(*jsonx.Object)
	snap := &mcpclient.Snapshot{}
	for _, sv := range g.Val("servers").([]any) {
		so := sv.(*jsonx.Object)
		st := mcpclient.ServerState{Name: so.Val("name").(string), Initialized: true}
		for _, x := range so.Val("tools").([]any) {
			st.Tools = append(st.Tools, x.(*jsonx.Object))
		}
		for _, x := range so.Val("resources").([]any) {
			st.Resources = append(st.Resources, x.(*jsonx.Object))
		}
		snap.Servers = append(snap.Servers, st)
	}
	var defs []*jsonx.Object
	for _, d := range g.Val("defs").([]any) {
		defs = append(defs, d.(*jsonx.Object))
	}
	return snap, defs, g.Val("prices").([]any)
}

// g35Res is a catalog answer listing defs' names as MCP tools.
func g35Res(defs []*jsonx.Object) *jsonx.Object {
	all := []any{}
	for _, d := range defs {
		e := jsonx.NewObject()
		e.Set("name", d.Val("name"))
		e.Set("from", "mcp")
		all = append(all, e)
	}
	b := jsonx.NewObject()
	b.Set("name", "Bash")
	b.Set("from", "builtin")
	all = append(all, b)
	res := jsonx.NewObject()
	res.Set("all", all)
	return res
}

func g35Wire(t *testing.T, d nodebridge.TurnTool) string {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(d); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// TestG35MCPDefs: Go's wire entries and prices of the MCP tools are Node's.
func TestG35MCPDefs(t *testing.T) {
	snap, defs, prices := g35Golden(t)
	if len(defs) < 5 {
		t.Fatalf("fixture has %d defs", len(defs))
	}
	got := mcpDefsFrom(snap, g35Res(defs))
	if len(got) != len(defs) {
		t.Fatalf("got %d defs, want %d", len(got), len(defs))
	}
	var safety turnprep.SafetyOverrides
	safety.Update(snap)
	tools := []nodebridge.TurnTool{}
	for _, want := range defs {
		name := want.Val("name").(string)
		d, ok := got[name]
		if !ok {
			t.Fatalf("%s: left out", name)
		}
		mode, ok := safety.Mode(name)
		if !ok {
			t.Fatalf("%s: no safety mode", name)
		}
		m := *d.MCP
		m.SafetyMode = mode
		d.MCP = &m
		if g, w := g35Wire(t, d), jsonx.MarshalString(want); g != w {
			t.Errorf("%s\n got %s\nwant %s", name, g, w)
		}
		tools = append(tools, d)
	}
	entries, why := turnprep.PriceTools(tools)
	if why != "" {
		t.Fatalf("PriceTools: %s", why)
	}
	if len(entries) != len(prices) {
		t.Fatalf("prices: %d, want %d", len(entries), len(prices))
	}
	for i, p := range prices {
		row := p.([]any)
		want := turnprep.ToolEntry{Name: row[0].(string), Units: int(row[1].(float64)), CJK: int(row[2].(float64))}
		if entries[i] != want {
			t.Errorf("price %d: got %+v, want %+v", i, entries[i], want)
		}
	}
}

// TestG35MCPDefsLeftOut: a tool the catalog names but Go cannot write (gone,
// a description that is not a string, a schema outside the port) is left
// out; a non-MCP entry is never one.
func TestG35MCPDefsLeftOut(t *testing.T) {
	parse := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v.(*jsonx.Object)
	}
	snap := &mcpclient.Snapshot{Servers: []mcpclient.ServerState{
		{Name: "s", Initialized: true, Tools: []*jsonx.Object{
			parse(`{"name":"ok","inputSchema":{"type":"object"}}`),
			parse(`{"name":"desc","description":3,"inputSchema":{"type":"object"}}`),
			parse(`{"name":"bad","inputSchema":"x"}`),
		}},
		{Name: "down", Initialized: false, Tools: []*jsonx.Object{parse(`{"name":"t","inputSchema":{"type":"object"}}`)}},
	}}
	all := []any{}
	for _, n := range []string{mcpclient.ToolID("s", "ok"), mcpclient.ToolID("s", "desc"), mcpclient.ToolID("s", "bad"), mcpclient.ToolID("down", "t"), "gone"} {
		e := jsonx.NewObject()
		e.Set("name", n)
		e.Set("from", "mcp")
		all = append(all, e)
	}
	e := jsonx.NewObject()
	e.Set("name", mcpclient.ToolID("s", "ok")+"x")
	e.Set("from", "builtin")
	all = append(all, e)
	res := jsonx.NewObject()
	res.Set("all", all)
	got := mcpDefsFrom(snap, res)
	if len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	d, ok := got[mcpclient.ToolID("s", "ok")]
	if !ok || d.MCP == nil || d.MCP.Server != "s" || d.MCP.Tool != "ok" {
		t.Fatalf("ok: %+v", d)
	}
}

// TestG35TurnMCPDefsGates: the kill switch, Node's MCP, no catalog and a
// catalog of an older MCP state leave the MCP tools Node's.
func TestG35TurnMCPDefsGates(t *testing.T) {
	in := func(seq any) *jsonx.Object {
		c := jsonx.NewObject()
		if seq != nil {
			c.Set("mcpSeq", seq)
		}
		o := jsonx.NewObject()
		o.Set("catalog", c)
		return o
	}
	res := jsonx.NewObject()
	res.Set("all", []any{})
	s := &Server{}
	if _, why := s.turnMCPDefs(in(0.0), res); why != "the MCP servers are Node's" {
		t.Fatalf("no MCP: %q", why)
	}
	s.MCP = &mcpclient.Manager{}
	for _, c := range []struct {
		in   *jsonx.Object
		res  *jsonx.Object
		why  string
		kill bool
	}{
		{in(0.0), res, "", false},
		{in(int64(0)), res, "", false},
		{in(1.0), res, "the MCP state moved on since the catalog", false},
		{in(nil), res, "the MCP state moved on since the catalog", false},
		{in(0.0), nil, "no catalog", false},
		{jsonx.NewObject(), res, "no catalog request", false},
		{in(0.0), res, "ALMA_NODE_MCP_DEFS=1", true},
	} {
		if c.kill {
			t.Setenv("ALMA_NODE_MCP_DEFS", "1")
		}
		defs, why := s.turnMCPDefs(c.in, c.res)
		if why != c.why || (why == "") != (defs != nil) {
			t.Fatalf("%v: %v %q, want %q", jsonx.MarshalString(c.in), defs, why, c.why)
		}
	}
}
