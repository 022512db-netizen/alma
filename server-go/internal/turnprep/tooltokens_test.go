package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

func filled(key string) nodebridge.TurnTool {
	tools := []nodebridge.TurnTool{{Name: key, Builtin: key}}
	if key == turntools.HashlineEditKey {
		tools[0].Name = "Edit"
	}
	if err := nodebridge.FillBuiltinTools(tools); err != nil {
		panic(err)
	}
	return tools[0]
}

func TestPriceTools(t *testing.T) {
	bash, _ := turntools.BuiltinTokens("Bash")
	hl, _ := turntools.BuiltinTokens(turntools.HashlineEditKey)
	tools := []nodebridge.TurnTool{filled("Bash"), filled(turntools.HashlineEditKey), {Name: "Read", Builtin: "Read"}}
	got, why := PriceTools(tools)
	read, _ := turntools.BuiltinTokens("Read")
	want := []ToolEntry{{"Bash", bash.Units, bash.CJK}, {"Edit", hl.Units, hl.CJK}, {"Read", read.Units, read.CJK}}
	if why != "" || len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("PriceTools = %v %q, want %v", got, why, want)
	}
	if got[1].Units == filledUnits(t, "Edit") {
		t.Fatal("hashline Edit priced as the str_replace one")
	}
	if got, why := PriceTools(nil); got == nil || len(got) != 0 || why != "" {
		t.Fatalf("no tools = %v %q", got, why)
	}
	// An MCP tool is priced as getMCPToolSet's (G35); one with a field that
	// tool never has is not.
	mcp := filled("Grep")
	mcp.MCP = &nodebridge.TurnMCPTool{Server: "s", Tool: "Grep"}
	if got, why := PriceTools([]nodebridge.TurnTool{mcp}); why != "" || len(got) != 1 || got[0].Name != "Grep" {
		t.Fatalf("mcp: %v %q", got, why)
	}
	strict := true
	mcp.Strict = &strict
	for _, c := range []struct {
		tool nodebridge.TurnTool
		why  string
	}{
		{mcp, "mcp tool Grep"},
		{nodebridge.TurnTool{Name: "lookup", Type: "function", InputSchema: []byte(`{}`)}, "not a catalog built-in: lookup"},
		{func() nodebridge.TurnTool { x := filled("Glob"); x.Description += "!"; return x }(), "not a catalog built-in: Glob"},
	} {
		if got, why := PriceTools([]nodebridge.TurnTool{filled("Bash"), c.tool}); got != nil || why != c.why {
			t.Fatalf("%s: %v %q", c.tool.Name, got, why)
		}
	}
}

func filledUnits(t *testing.T, key string) int {
	tok, ok := turntools.BuiltinTokens(key)
	if !ok {
		t.Fatal(key)
	}
	return tok.Units
}

func TestCompareTools(t *testing.T) {
	node, ok := NodeToolEntries([][]any{{"Bash", 1907.0, 0.0}, {"gone", -1.0, 0.0}, {"Read", 1780.0, 2.0}})
	if !ok {
		t.Fatal("NodeToolEntries")
	}
	if _, ok := NodeToolEntries([][]any{{"Bash", 1.5, 0.0}}); ok {
		t.Fatal("fractional units read")
	}
	if _, ok := NodeToolEntries([][]any{{"Bash", 1.0}}); ok {
		t.Fatal("two-element entry read")
	}
	same := []ToolEntry{{"Read", 1780, 2}, {"Bash", 1907, 0}}
	if d := CompareTools(same, node); d != "" || !SameToolNames(same, node) {
		t.Fatalf("same = %q", d)
	}
	if d := CompareTools([]ToolEntry{{"Bash", 1907, 0}, {"Read", 1781, 2}}, node); d != "Read go [1781 2] node [1780 2]" {
		t.Fatalf("units = %q", d)
	}
	other := []ToolEntry{{"Bash", 1907, 0}, {"Glob", 9, 0}}
	if d := CompareTools(other, node); d != "Read only in node [1780 2]; Glob only in go [9 0]" || SameToolNames(other, node) {
		t.Fatalf("names = %q", d)
	}
}

func TestJSStringUnits(t *testing.T) {
	// JSON.stringify("a\"\\\n\u0001😀中") is "a\"\\\n\u0001😀中" quoted: 18 UTF-16 units.
	if got := jsStringUnits("a\"\\\n\x01😀中"); got != 18 {
		t.Fatalf("jsStringUnits = %d, want 18", got)
	}
	if got := jsStringUnits(""); got != 2 {
		t.Fatalf("empty = %d", got)
	}
	if got := cjkChars("读取 ファイル 파일 x"); got != 2+4+2 {
		t.Fatalf("cjkChars = %d", got)
	}
}

func TestPriceRunScriptNotAsRecorded(t *testing.T) {
	rs := nodebridge.TurnTool{Name: "run_script", Type: "function", Description: "d", InputSchema: []byte(`{"type":"object"}`)}
	if got, why := PriceTools([]nodebridge.TurnTool{rs}); got != nil || why != "run_script not as recorded" {
		t.Fatalf("other schema: %v %q", got, why)
	}
}
