package turns

// Input validation for the native tools without a Node round trip. The AI SDK
// validates every tool call's input against the tool's zod schema when it
// parses the call (runner.go: /turn/validate). For Read, Write, Edit, Grep and
// Glob Go knows the schema and builds zod's output itself: the schema's keys
// in its order, defaults filled, unknown keys stripped, coercedBoolean's
// "true"/"false" turned into booleans. Anything zod would reject (or that Go
// is unsure of) goes to Node, which produces the error text the model sees.
//
// testdata/native_validate.json pins this against the real schemas: Go's
// TestNativeValidate and electron/tools/nativeValidate.test.ts run the same
// cases, and both check each tool's key list.

import (
	"math"
	"regexp"
	"slices"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/providers"
)

type nvKind int

const (
	nvString nvKind = iota
	nvInt
	nvBool      // coercedBoolean()
	nvPlainBool // z.boolean()
	nvURL       // z.string().url(): only URLs Go and WHATWG read alike
	nvStrArray  // z.array(z.string())
	nvObjArray  // z.array(z.object(item)).max(maxItems)
	nvNumber    // z.number()
	nvUUID      // z.string().uuid()
)

type nvField struct {
	name     string
	kind     nvKind
	optional bool
	def      any // the .default() value (nil: none)
	minLen   int // z.string().min(n)
	enum     []string
	positive bool // .positive(); otherwise .nonnegative() for ints
	nonneg   bool // nvNumber's .min(0)
	max      float64
	item     []nvField // nvObjArray's element schema
	maxItems int       // nvObjArray's .max(n) (0: none)
	minItems int       // nvObjArray's .min(n)
	nullable bool      // .nullable(): null passes as null
}

func nvStr(name string) nvField { return nvField{name: name, kind: nvString} }
func nvOpt(f nvField) nvField   { f.optional = true; return f }
func nvDef(f nvField, d any) nvField {
	f.optional = true
	f.def = d
	return f
}

// nativeSchemas mirror read.ts, write.ts, edit.ts (str_replace), grep.ts,
// glob.ts, bash.ts, bashOutput.ts, killShell.ts, webFetch.ts, webSearch.ts,
// attemptCompletion.ts, generativeUI.ts, skill.ts, toolSearch.ts and
// slashCommand.ts and askUserQuestion.ts's input schemas, and
// ptcExecutorTool.ts's runScriptInputSchema (run_script), keys in their
// order.
var nativeSchemas = map[string][]nvField{
	"Read": {
		nvStr("file_path"),
		nvDef(nvField{name: "offset", kind: nvInt}, float64(1)),
		nvOpt(nvField{name: "limit", kind: nvInt, positive: true, max: 10000}),
	},
	"Write": {
		nvStr("file_path"),
		nvStr("content"),
		nvDef(nvField{name: "create_directories", kind: nvBool}, true),
	},
	"Edit": {
		nvStr("file_path"),
		{name: "old_string", kind: nvString, minLen: 1},
		nvDef(nvStr("new_string"), ""),
		nvDef(nvField{name: "replace_all", kind: nvBool}, false),
	},
	// edit.ts hashlineInputSchema (hashline mode's Edit).
	"PresentationListDesigns": {
		nvDef(nvStr("query"), ""),
		nvDef(nvField{name: "limit", kind: nvInt, positive: true, max: 8}, float64(4)),
	},
	"PresentationListLayouts": {
		nvDef(nvStr("query"), ""),
		nvOpt(nvField{name: "role", kind: nvString, enum: []string{"hero", "supporting", "data", "transition", "summary"}}),
		nvDef(nvField{name: "layout", kind: nvString, enum: []string{"wide", "standard"}}, "wide"),
		nvDef(nvField{name: "limit", kind: nvInt, positive: true, max: 10}, float64(6)),
	},
	"PresentationListIcons": {
		nvDef(nvStr("query"), ""),
		nvDef(nvField{name: "limit", kind: nvInt, positive: true, max: 50}, float64(24)),
	},
	"PresentationValidate": {
		{name: "presentation_id", kind: nvUUID},
	},
	"EditHashline": {
		nvStr("path"),
		{name: "edits", kind: nvObjArray, minItems: 1, item: []nvField{
			{name: "op", kind: nvString, enum: []string{"replace", "append", "prepend"}},
			nvOpt(nvStr("pos")),
			nvOpt(nvStr("end")),
			{name: "lines", kind: nvStrArray, optional: true, nullable: true},
		}},
	},
	"Grep": {
		{name: "pattern", kind: nvString, minLen: 1},
		nvDef(nvStr("path"), "."),
		nvOpt(nvStr("glob")),
		nvOpt(nvStr("type")),
		nvDef(nvField{name: "output_mode", kind: nvString, enum: []string{"content", "files_with_matches", "count"}}, "files_with_matches"),
		nvOpt(nvField{name: "-i", kind: nvBool}),
		nvOpt(nvField{name: "-n", kind: nvBool}),
		nvOpt(nvField{name: "-A", kind: nvInt}),
		nvOpt(nvField{name: "-B", kind: nvInt}),
		nvOpt(nvField{name: "-C", kind: nvInt}),
		nvOpt(nvField{name: "multiline", kind: nvBool}),
		nvOpt(nvField{name: "head_limit", kind: nvInt, positive: true}),
		nvDef(nvField{name: "offset", kind: nvInt}, float64(0)),
	},
	"run_script": {
		{name: "description", kind: nvString, minLen: 1},
		{name: "code", kind: nvString, minLen: 1},
		nvOpt(nvField{name: "language", kind: nvString, enum: []string{"typescript", "javascript"}}),
		nvOpt(nvField{name: "timeout_ms", kind: nvInt, positive: true, max: 600_000}),
	},
	"Glob": {
		{name: "pattern", kind: nvString, minLen: 1},
		nvDef(nvStr("path"), "."),
		nvDef(nvField{name: "limit", kind: nvInt, positive: true, max: 2000}, float64(200)),
		nvDef(nvField{name: "includeStats", kind: nvBool}, true),
	},
	"Bash": {
		{name: "command", kind: nvString, minLen: 1},
		{name: "description", kind: nvString, minLen: 1},
		nvOpt(nvField{name: "timeout", kind: nvInt, positive: true, max: 600000}),
		nvDef(nvField{name: "run_in_background", kind: nvBool}, false),
	},
	"TaskOutput": {
		nvStr("task_id"),
		nvDef(nvField{name: "block", kind: nvBool}, true),
		nvDef(nvField{name: "timeout", kind: nvNumber, nonneg: true, max: 600000}, float64(30000)),
	},
	"BashOutput": {
		nvStr("bash_id"),
		nvOpt(nvStr("filter")),
		nvOpt(nvField{name: "block", kind: nvPlainBool}),
		nvOpt(nvField{name: "timeout", kind: nvInt, max: 60000}),
	},
	"KillShell": {
		nvStr("shell_id"),
	},
	"WebFetch": {
		{name: "url", kind: nvURL},
		{name: "prompt", kind: nvString, minLen: 1},
		nvDef(nvField{name: "max_bytes", kind: nvInt, positive: true, max: 2_000_000}, float64(200_000)),
	},
	"WebSearch": {
		{name: "query", kind: nvString, minLen: 2},
		nvOpt(nvField{name: "allowed_domains", kind: nvStrArray}),
		nvOpt(nvField{name: "blocked_domains", kind: nvStrArray}),
		nvDef(nvField{name: "max_results", kind: nvInt, positive: true, max: 10}, float64(5)),
		nvDef(nvField{name: "include_markdown", kind: nvPlainBool}, false),
	},
	"ToolSearch": {
		{name: "query", kind: nvString, minLen: 1},
		nvDef(nvField{name: "type", kind: nvString, enum: []string{"builtin", "mcp", "plugin", "all"}}, "all"),
		nvDef(nvField{name: "limit", kind: nvInt, positive: true, max: 50}, float64(20)),
	},
	"SlashCommand": {{name: "command", kind: nvString, minLen: 1}},
	"BrowserOpen":  {{name: "url", kind: nvURL}},
	"BrowserClick": {nvStr("selector")},
	"BrowserEval":  {nvStr("code")},
	"BrowserType": {
		nvStr("selector"),
		nvStr("text"),
		nvDef(nvField{name: "pressEnter", kind: nvPlainBool}, false),
	},
	"AskUserQuestion": {{name: "questions", kind: nvObjArray, minItems: 1, item: []nvField{
		nvStr("question"),
		nvStr("header"),
		nvOpt(nvField{name: "multiSelect", kind: nvPlainBool}),
		{name: "options", kind: nvObjArray, item: []nvField{nvStr("label"), nvOpt(nvStr("description"))}},
	}}},
	"Skill": {
		{name: "skill", kind: nvString, minLen: 1},
	},
	"AttemptCompletion": {
		nvStr("result"),
		nvOpt(nvStr("command")),
	},
	"widgetReadme": {
		{name: "modules", kind: nvStrArray, enum: genUIModuleNames()},
	},
	"widgetRenderer": {
		nvStr("title"),
		nvStr("description"),
		nvStr("html"),
	},
	"pieChart": []nvField{
		nvStr("title"),
		nvStr("description"),
		{name: "data", kind: nvObjArray, item: []nvField{nvStr("label"), {name: "value", kind: nvNumber}}},
	},
	"barChart": []nvField{
		nvStr("title"),
		nvStr("description"),
		{name: "data", kind: nvObjArray, item: []nvField{nvStr("label"), {name: "value", kind: nvNumber}}},
	},
}

// nativeValidate returns zod's parsed value for a native tool's input, or
// ok=false to let Node validate it.
func nativeValidate(kind string, v any) (*jsjson.Object, bool) {
	fields, known := nativeSchemas[kind]
	if !known {
		return nil, false
	}
	return nvObject(fields, v)
}

// nvObject is z.object(fields).parse(v): the keys in schema order, unknown
// ones stripped.
func nvObject(fields []nvField, v any) (*jsjson.Object, bool) {
	in, isObj := v.(*jsjson.Object)
	if !isObj || in == nil {
		return nil, false
	}
	out := jsjson.NewObject()
	for _, f := range fields {
		x, present := in.Get(f.name)
		if !present || jsjson.IsUndefined(x) {
			if f.def != nil {
				out.Set(f.name, f.def)
				continue
			}
			if f.optional {
				continue
			}
			return nil, false
		}
		if x == nil && f.nullable {
			out.Set(f.name, nil)
			continue
		}
		val, ok := f.check(x)
		if !ok {
			return nil, false
		}
		out.Set(f.name, val)
	}
	return out, true
}

func (f nvField) check(x any) (any, bool) {
	switch f.kind {
	case nvString:
		s, ok := x.(string)
		if !ok || htmlmd.UTF16Len(s) < f.minLen {
			return nil, false
		}
		if f.enum != nil {
			for _, e := range f.enum {
				if s == e {
					return s, true
				}
			}
			return nil, false
		}
		return s, true
	case nvInt:
		n, ok := x.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) || math.Abs(n) > 1<<53-1 {
			return nil, false
		}
		if n < 0 || (f.positive && n == 0) || (f.max != 0 && n > f.max) {
			return nil, false
		}
		if n == 0 {
			n = 0 // -0 → 0, as JSON round trips it
		}
		return n, true
	case nvBool:
		switch b := x.(type) {
		case bool:
			return b, true
		case string:
			if b == "true" {
				return true, true
			}
			if b == "false" {
				return false, true
			}
		}
		return nil, false
	case nvPlainBool:
		b, ok := x.(bool)
		return b, ok
	case nvURL:
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		if _, ok := providers.ParseFetchURL(s); !ok {
			return nil, false
		}
		return s, true
	case nvUUID:
		s, ok := x.(string)
		if !ok || !presUUID.MatchString(s) {
			return nil, false
		}
		return s, true
	case nvNumber:
		n, ok := x.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) || f.nonneg && n < 0 || f.max != 0 && n > f.max {
			return nil, false
		}
		if n == 0 {
			n = 0 // -0 → 0, as JSON round trips it
		}
		return n, true
	case nvStrArray:
		a, ok := x.([]any)
		if !ok {
			return nil, false
		}
		out := make([]any, len(a))
		for i, e := range a {
			s, ok := e.(string)
			if !ok || (f.enum != nil && !slices.Contains(f.enum, s)) {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	case nvObjArray:
		a, ok := x.([]any)
		if !ok || (f.maxItems != 0 && len(a) > f.maxItems) || len(a) < f.minItems {
			return nil, false
		}
		out := make([]any, len(a))
		for i, e := range a {
			o, ok := nvObject(f.item, e)
			if !ok {
				return nil, false
			}
			out[i] = o
		}
		return out, true
	}
	return nil, false
}

// presUUID is zod 4's z.string().uuid() pattern (core/regexes.js uuid()).
var presUUID = regexp.MustCompile(`^([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff)$`)
