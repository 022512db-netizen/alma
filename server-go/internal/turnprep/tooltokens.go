package turnprep

// G7 step 2: the tool definitions' share of the fixed overhead
// (toolDefinitionTokens), priced in Go. Node prices JSON.stringify of its
// AI SDK tool objects; compactOverheadForWire (electron/go-turn-bridge.ts)
// sends each selectedTools entry as [name, UTF-16 length of `"name":<JSON>`,
// CJK characters]. Go prices a built-in from turntools' recorded table
// (builtin_tool_tokens.json) and an MCP tool from its entry (G35); any other
// tool (a plugin's, a built-in whose definition differs from the catalog's)
// is not priced in Go, and Node's entries stay in use.

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

// ToolEntry is one compactOverheadForWire tools entry. Units -1: an entry
// JSON.stringify leaves out.
type ToolEntry struct {
	Name       string
	Units, CJK int
}

// PriceTools prices a turn's tools, in their order, as compactOverheadForWire
// does. When one cannot be priced in Go it returns nil and why.
func PriceTools(tools []nodebridge.TurnTool) ([]ToolEntry, string) {
	out := make([]ToolEntry, 0, len(tools))
	for i := range tools {
		t := &tools[i]
		if t.MCP != nil {
			e, ok := priceMCP(t)
			if !ok {
				return nil, "mcp tool " + t.Name
			}
			out = append(out, e)
			continue
		}
		if t.Name == "run_script" && t.Builtin == "" {
			e, ok := priceRunScript(t)
			if !ok {
				return nil, "run_script not as recorded"
			}
			out = append(out, e)
			continue
		}
		key := t.Builtin
		if key == "" {
			key = turntools.MatchBuiltin(t.Name, wireDef(t))
		}
		if key == "" {
			return nil, "not a catalog built-in: " + t.Name
		}
		tok, ok := turntools.BuiltinTokens(key)
		if !ok || tok.Name != t.Name {
			return nil, "no token entry for " + key
		}
		out = append(out, ToolEntry{Name: t.Name, Units: tok.Units, CJK: tok.CJK})
	}
	return out, ""
}

// priceRunScript prices run_script as its recorded frame plus its
// description's JSON string.
func priceRunScript(t *nodebridge.TurnTool) (ToolEntry, bool) {
	if t.Type != "" && t.Type != "function" || t.ID != "" || len(t.Args) != 0 || t.Strict != nil || len(t.ProviderOptions) != 0 {
		return ToolEntry{}, false
	}
	f, ok := turntools.RunScriptTokens(t.InputSchema)
	if !ok {
		return ToolEntry{}, false
	}
	return ToolEntry{Name: t.Name, Units: f.Units + jsStringUnits(t.Description), CJK: f.CJK + cjkChars(t.Description)}, true
}

// priceMCP (G35) prices an MCP tool as getMCPToolSet's tool object
// stringifies: {"description":…,"inputSchema":{"jsonSchema":<the schema>}}
// (execute, toModelOutput and the symbol-keyed meta are left out).
func priceMCP(t *nodebridge.TurnTool) (ToolEntry, bool) {
	if t.Type != "function" || t.ID != "" || len(t.Args) != 0 || t.Strict != nil || len(t.ProviderOptions) != 0 ||
		t.Description == "" || len(t.InputSchema) == 0 || !utf8.Valid(t.InputSchema) {
		return ToolEntry{}, false
	}
	schema := string(t.InputSchema)
	const head, mid, tail = `{"description":`, `,"inputSchema":{"jsonSchema":`, `}}`
	units := jsStringUnits(t.Name) + 1 + len(head) + jsStringUnits(t.Description) + len(mid) + utf16Len(schema) + len(tail)
	return ToolEntry{Name: t.Name, Units: units, CJK: cjkChars(t.Name) + cjkChars(t.Description) + cjkChars(schema)}, true
}

// utf16Len is a JS string's length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// jsStringUnits is the UTF-16 length of JSON.stringify(s).
func jsStringUnits(s string) int {
	n := 2
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || r == '\b' || r == '\f' || r == '\n' || r == '\r' || r == '\t':
			n += 2
		case r < 0x20:
			n += 6
		case r >= 0x10000:
			n += 2
		default:
			n++
		}
	}
	return n
}

// cjkChars is token-counter.ts countCjkChars.
func cjkChars(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff || r >= 0x3400 && r <= 0x4dbf || r >= 0x3040 && r <= 0x309f || r >= 0x30a0 && r <= 0x30ff || r >= 0xac00 && r <= 0xd7af {
			n++
		}
	}
	return n
}

func wireDef(t *nodebridge.TurnTool) *turntools.Def {
	d := &turntools.Def{
		Name:            t.Name,
		Type:            t.Type,
		InputSchema:     t.InputSchema,
		ID:              t.ID,
		Args:            t.Args,
		Strict:          t.Strict,
		ProviderOptions: t.ProviderOptions,
	}
	if t.Description != "" {
		desc := t.Description
		d.Description = &desc
	}
	return d
}

// NodeToolEntries reads compactOverheadForWire's tools; ok false when they
// are not the shape Node sends.
func NodeToolEntries(tools [][]any) ([]ToolEntry, bool) {
	out := make([]ToolEntry, 0, len(tools))
	for _, t := range tools {
		if len(t) != 3 {
			return nil, false
		}
		name, ok1 := t[0].(string)
		units, ok2 := t[1].(float64)
		cjk, ok3 := t[2].(float64)
		if !ok1 || !ok2 || !ok3 || units != float64(int(units)) || cjk != float64(int(cjk)) {
			return nil, false
		}
		out = append(out, ToolEntry{Name: name, Units: int(units), CJK: int(cjk)})
	}
	return out, true
}

// CompareTools compares Go's entries with Node's (entries JSON.stringify
// leaves out count for nothing on either side). It returns "" when they
// price the same, else the first difference.
func CompareTools(goTools, node []ToolEntry) string {
	index := func(es []ToolEntry) map[string]ToolEntry {
		m := make(map[string]ToolEntry, len(es))
		for _, e := range es {
			if e.Units >= 0 {
				m[e.Name] = e
			}
		}
		return m
	}
	g, n := index(goTools), index(node)
	var diffs []string
	for _, e := range node {
		ge, ok := g[e.Name]
		switch {
		case e.Units < 0:
		case !ok:
			diffs = append(diffs, fmt.Sprintf("%s only in node [%d %d]", e.Name, e.Units, e.CJK))
		case ge.Units != e.Units || ge.CJK != e.CJK:
			diffs = append(diffs, fmt.Sprintf("%s go [%d %d] node [%d %d]", e.Name, ge.Units, ge.CJK, e.Units, e.CJK))
		}
	}
	for _, e := range goTools {
		if _, ok := n[e.Name]; !ok && e.Units >= 0 {
			diffs = append(diffs, fmt.Sprintf("%s only in go [%d %d]", e.Name, e.Units, e.CJK))
		}
	}
	if len(diffs) > 3 {
		diffs = append(diffs[:3], fmt.Sprintf("… %d more", len(diffs)-3))
	}
	return strings.Join(diffs, "; ")
}

// SameToolNames reports whether both sides price the same tools (entries
// JSON.stringify leaves out aside).
func SameToolNames(goTools, node []ToolEntry) bool {
	names := func(es []ToolEntry) map[string]bool {
		m := make(map[string]bool, len(es))
		for _, e := range es {
			if e.Units >= 0 {
				m[e.Name] = true
			}
		}
		return m
	}
	g, n := names(goTools), names(node)
	if len(g) != len(n) {
		return false
	}
	for k := range g {
		if !n[k] {
			return false
		}
	}
	return true
}
