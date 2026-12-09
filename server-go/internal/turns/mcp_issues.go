package turns

// G166: the error an MCP tool's input gets when its zod refuses it, written
// in Go as zod 4 writes it (native_issues.go's issues, over the zod that
// compileMCPSchema read back), so a refused call no longer wakes Node to
// word it. server/testdata/g35_mcp.json holds the refused inputs' causes as Node
// gave them (electron/mcp-turn-defs.golden.test.ts).

import (
	"math"
	"slices"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// issues is the error text of an input parse refused, or ok=false where Go
// is unsure of it (or finds nothing wrong).
func (z *zodNode) issues(v any) (string, bool) {
	var l nvIssues
	z.collect(&l, []any{}, v)
	if l.unsure || len(l.list) == 0 {
		return "", false
	}
	return renderIssues(l.list)
}

func (z *zodNode) collect(l *nvIssues, path []any, x any) {
	switch z.kind {
	case zodAny:
	case zodString:
		if _, ok := x.(string); !ok {
			l.invalidType(path, "string", x)
		}
	case zodEnum:
		if s, ok := x.(string); !ok || !slices.Contains(z.enum, s) {
			l.invalidValue(path, z.enum)
		}
	case zodNumber, zodInt:
		n, ok := x.(float64)
		if !ok {
			l.invalidType(path, "number", x)
			return
		}
		if math.IsNaN(n) {
			l.unsure = true
			return
		}
		if math.IsInf(n, 0) {
			// z.number() names a non-finite number by what it is
			l.addMsg(false, path, "Invalid input: expected number, received number", "expected", "number", "code", "invalid_type", "received", "Infinity")
			return
		}
		if z.kind == zodInt {
			l.intChecks(path, n)
		}
	case zodBool:
		if _, ok := x.(bool); !ok {
			l.invalidType(path, "boolean", x)
		}
	case zodNull:
		if x != nil {
			l.invalidType(path, "null", x)
		}
	case zodArray:
		a, ok := x.([]any)
		if !ok {
			l.invalidType(path, "array", x)
			return
		}
		for i, e := range a {
			z.items.collect(l, append(slices.Clone(path), float64(i)), e)
		}
	case zodObject:
		in, ok := x.(*jsjson.Object)
		if !ok || in == nil {
			l.invalidType(path, "object", x)
			return
		}
		for i, k := range z.keys {
			v, present := in.Get(k)
			if !present || jsjson.IsUndefined(v) {
				if !z.required[i] {
					continue
				}
				v = jsjson.Undefined
			}
			z.props[i].collect(l, append(slices.Clone(path), k), v)
		}
	case zodRecord:
		in, ok := x.(*jsjson.Object)
		if !ok || in == nil {
			l.invalidType(path, "record", x)
			return
		}
		if in.Has("__proto__") {
			l.unsure = true
		}
	default:
		l.unsure = true
	}
}
