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

	"github.com/yetone/alma/server-go/ai/jsjson"
)

type nvKind int

const (
	nvString nvKind = iota
	nvInt
	nvBool      // coercedBoolean()
	nvPlainBool // z.boolean()
)

type nvField struct {
	name     string
	kind     nvKind
	optional bool
	def      any // the .default() value (nil: none)
	minLen   int // z.string().min(n)
	enum     []string
	positive bool // .positive(); otherwise .nonnegative() for ints
	max      float64
}

func nvStr(name string) nvField { return nvField{name: name, kind: nvString} }
func nvOpt(f nvField) nvField   { f.optional = true; return f }
func nvDef(f nvField, d any) nvField {
	f.optional = true
	f.def = d
	return f
}

// nativeSchemas mirror read.ts, write.ts, edit.ts (str_replace), grep.ts,
// glob.ts, bash.ts, bashOutput.ts and killShell.ts's input schemas, keys in
// their order.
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
	"BashOutput": {
		nvStr("bash_id"),
		nvOpt(nvStr("filter")),
		nvOpt(nvField{name: "block", kind: nvPlainBool}),
		nvOpt(nvField{name: "timeout", kind: nvInt, max: 60000}),
	},
	"KillShell": {
		nvStr("shell_id"),
	},
}

// nativeValidate returns zod's parsed value for a native tool's input, or
// ok=false to let Node validate it.
func nativeValidate(kind string, v any) (*jsjson.Object, bool) {
	fields, known := nativeSchemas[kind]
	if !known {
		return nil, false
	}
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
		if !ok || len(s) < f.minLen {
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
	}
	return nil, false
}
