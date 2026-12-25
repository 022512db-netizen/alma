package turns

// G165: the error a native tool's input gets when its schema refuses it.
// The AI SDK hands the model getErrorMessage(cause) of a failed
// safeValidateTypes, which for these schemas is zod 4's ZodError message:
// JSON.stringify(issues, null, 2). Node used to be woken for each bad call
// just to write that text; nativeIssues writes it in Go, issue by issue as
// zod 4.3 does (its keys in zod's order, the en locale's messages), and
// answers ok=false wherever Go is not sure, so Node still writes those.
//
// testdata/native_issues.json pins it: inputs probed field by field against
// the real schemas, with what zod answered (electron/tools/nativeValidate.test.ts
// checks the same file against the schemas).

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/providers"
)

// taskRefineMessage is taskInputSchema's superRefine issue.
const taskRefineMessage = "Provide either subagent_type or agent_id (or set handoff.harness.enabled for autonomous multi-sprint builds)."

const nvMaxSafe = 1<<53 - 1

type nvIssue struct {
	o    *jsjson.Object
	cont bool // zod's continue: a check's issue, after which later checks still run
}

type nvIssues struct {
	list   []nvIssue
	unsure bool
}

// aborted is zod's util.aborted: an issue that stops later checks.
func (l *nvIssues) aborted() bool {
	for _, i := range l.list {
		if !i.cont {
			return true
		}
	}
	return false
}

func (l *nvIssues) add(cont bool, path []any, kv ...any) {
	o := jsjson.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	o.Set("path", slices.Clone(path))
	l.list = append(l.list, nvIssue{o, cont})
}

func (l *nvIssues) addMsg(cont bool, path []any, msg string, kv ...any) {
	l.add(cont, path, kv...)
	l.list[len(l.list)-1].o.Set("message", msg)
}

// zodType is zod's util.parsedType for a decoded JSON value.
func zodType(x any) (string, bool) {
	switch t := x.(type) {
	case nil:
		return "null", true
	case bool:
		return "boolean", true
	case string:
		return "string", true
	case float64:
		if math.IsNaN(t) {
			return "NaN", true
		}
		return "number", true
	case []any:
		return "array", true
	case *jsjson.Object:
		if t == nil {
			return "", false
		}
		return "object", true
	}
	if jsjson.IsUndefined(x) {
		return "undefined", true
	}
	return "", false
}

func (l *nvIssues) invalidType(path []any, expected string, x any) {
	got, ok := zodType(x)
	if !ok {
		l.unsure = true
		return
	}
	l.addMsg(false, path, "Invalid input: expected "+expected+", received "+got, "expected", expected, "code", "invalid_type")
}

func (l *nvIssues) invalidValue(path []any, values []string) {
	vals := make([]any, len(values))
	quoted := make([]string, len(values))
	for i, v := range values {
		vals[i] = v
		quoted[i] = `"` + v + `"`
	}
	msg := "Invalid option: expected one of " + strings.Join(quoted, "|")
	if len(values) == 1 {
		msg = "Invalid input: expected " + quoted[0]
	}
	l.addMsg(false, path, msg, "code", "invalid_value", "values", vals)
}

var nvSizing = map[string]string{"string": "characters", "array": "items"}

func nvBound(origin, word, adj string, n float64) string {
	if unit := nvSizing[origin]; unit != "" {
		return word + ": expected " + origin + " to have " + adj + jsjson.FormatNumber(n) + " " + unit
	}
	return word + ": expected " + origin + " to be " + adj + jsjson.FormatNumber(n)
}

func (l *nvIssues) tooSmall(path []any, origin string, min float64, inclusive bool) {
	adj := ">"
	if inclusive {
		adj = ">="
	}
	l.addMsg(true, path, nvBound(origin, "Too small", adj, min), "origin", origin, "code", "too_small", "minimum", min, "inclusive", inclusive)
}

func (l *nvIssues) tooBig(path []any, origin string, max float64) {
	l.addMsg(true, path, nvBound(origin, "Too big", "<=", max), "origin", origin, "code", "too_big", "maximum", max, "inclusive", true)
}

// lengths is a .min(n) / .max(n) on a string or an array. zod runs these
// even after the type failed (their `when`), on anything with a length.
func (l *nvIssues) lengths(path []any, x any, min, max int) {
	if min == 0 && max == 0 {
		return
	}
	var n int
	var origin string
	switch t := x.(type) {
	case string:
		n, origin = htmlmd.UTF16Len(t), "string"
	case []any:
		n, origin = len(t), "array"
	case *jsjson.Object:
		if t != nil && t.Has("length") {
			l.unsure = true // an object with a length key: zod measures it
		}
		return
	default:
		return
	}
	if min > 0 && n < min {
		l.tooSmall(path, origin, float64(min), true)
	}
	if max > 0 && n > max {
		l.tooBig(path, origin, float64(max))
	}
}

// numberChecks is the bounds of z.number() after its type passed.
func (l *nvIssues) numberChecks(f nvField, path []any, n float64) {
	switch {
	case f.minMsg != "":
		if n < f.min {
			l.addMsg(true, path, f.minMsg, "origin", "number", "code", "too_small", "minimum", f.min, "inclusive", true)
		}
	case f.atLeast1:
		if n < 1 {
			l.tooSmall(path, "number", 1, true)
		}
	case f.positive:
		if n <= 0 {
			l.tooSmall(path, "number", 0, false)
		}
	case f.kind == nvInt || f.nonneg:
		if n < 0 {
			l.tooSmall(path, "number", 0, true)
		}
	}
	if f.max != 0 && n > f.max {
		l.tooBig(path, "number", f.max)
	}
}

// intChecks is .int()'s check of a finite number: false when it aborts.
func (l *nvIssues) intChecks(path []any, n float64) bool {
	if n != math.Trunc(n) {
		l.addMsg(false, path, "Invalid input: expected int, received number", "expected", "int", "format", "safeint", "code", "invalid_type")
		return false
	}
	const note = "Integers must be within the safe integer range."
	if n > nvMaxSafe {
		l.addMsg(true, path, "Too big: expected int to be <="+strconv.Itoa(nvMaxSafe), "code", "too_big", "maximum", float64(nvMaxSafe), "note", note, "origin", "int", "inclusive", true)
	} else if n < -nvMaxSafe {
		l.addMsg(true, path, "Too small: expected int to be >=-"+strconv.Itoa(nvMaxSafe), "code", "too_small", "minimum", float64(-nvMaxSafe), "note", note, "origin", "int", "inclusive", true)
	}
	return true
}

// field adds the issues of one present value (undefined for a missing one).
func (l *nvIssues) field(f nvField, path []any, x any) {
	if f.coerce {
		x = coerceJSON(x)
	}
	if x == nil && f.nullable {
		return
	}
	switch f.kind {
	case nvString:
		if f.enum != nil {
			if s, ok := x.(string); !ok || !slices.Contains(f.enum, s) {
				l.invalidValue(path, f.enum)
			}
			return
		}
		if _, ok := x.(string); !ok {
			l.invalidType(path, "string", x)
		}
		l.lengths(path, x, f.minLen, f.maxLen)
	case nvInt:
		n, ok := x.(float64)
		if !ok {
			l.invalidType(path, "number", x)
			return
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			l.unsure = true
			return
		}
		if !l.intChecks(path, n) {
			return
		}
		l.numberChecks(f, path, n)
	case nvNumber:
		if s, isStr := x.(string); isStr && f.digits {
			if nvDigits.MatchString(s) {
				p, err := strconv.ParseFloat(strings.Trim(s, nvJSSpace), 64)
				if err != nil {
					l.unsure = true
					return
				}
				x = p
			} else if !isASCII(s) {
				l.unsure = true // JS's \s takes more white space than Go's
				return
			}
		}
		n, ok := x.(float64)
		if !ok {
			l.invalidType(path, "number", x)
			return
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			l.unsure = true
			return
		}
		l.numberChecks(f, path, n)
	case nvBool, nvPlainBool:
		if _, ok := x.(bool); ok {
			return
		}
		if s, ok := x.(string); ok && f.kind == nvBool && (s == "true" || s == "false") {
			return
		}
		l.invalidType(path, "boolean", x)
	case nvURL:
		s, ok := x.(string)
		if !ok {
			l.invalidType(path, "string", x)
			return
		}
		if _, ok := providers.ParseFetchURL(s); ok {
			return
		}
		// new URL() needs a scheme, so a string with no colon is never
		// one; Go is unsure of the rest.
		if strings.Contains(s, ":") {
			l.unsure = true
			return
		}
		l.addMsg(true, path, "Invalid URL", "code", "invalid_format", "format", "url")
	case nvUUID:
		s, ok := x.(string)
		if !ok {
			l.invalidType(path, "string", x)
			return
		}
		if !presUUID.MatchString(s) {
			l.addMsg(true, path, "Invalid UUID", "origin", "string", "code", "invalid_format", "format", "uuid", "pattern", "/"+presUUID.String()+"/")
		}
	case nvStrArray:
		a, ok := x.([]any)
		if !ok {
			l.invalidType(path, "array", x)
			return
		}
		for i, e := range a {
			p := append(slices.Clone(path), float64(i))
			if f.enum != nil {
				if s, ok := e.(string); !ok || !slices.Contains(f.enum, s) {
					l.invalidValue(p, f.enum)
				}
				continue
			}
			if _, ok := e.(string); !ok {
				l.invalidType(p, "string", e)
			} else if f.minLen > 0 {
				l.lengths(p, e, f.minLen, 0)
			}
		}
	case nvObjArray:
		a, ok := x.([]any)
		if !ok {
			l.invalidType(path, "array", x)
		} else {
			for i, e := range a {
				l.object(f.item, append(slices.Clone(path), float64(i)), e)
			}
		}
		l.lengths(path, x, f.minItems, f.maxItems)
	case nvObj:
		l.object(f.item, path, x)
	case nvNodeOnly:
		if o, ok := x.(*jsjson.Object); ok && o != nil {
			l.unsure = true
			return
		}
		l.invalidType(path, "object", x)
	default:
		l.unsure = true
	}
}

// object is z.object(fields)'s issues: each key's in schema order.
func (l *nvIssues) object(fields []nvField, path []any, v any) {
	in, ok := v.(*jsjson.Object)
	if !ok || in == nil {
		l.invalidType(path, "object", v)
		return
	}
	for _, f := range fields {
		x, present := in.Get(f.name)
		if !present || jsjson.IsUndefined(x) {
			if f.def != nil || f.optional {
				continue
			}
			x = jsjson.Undefined
		}
		l.field(f, append(slices.Clone(path), f.name), x)
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// nativeIssues is the error text zod gives a native tool's refused input,
// or ok=false where Go is unsure of it (or finds nothing wrong).
func nativeIssues(kind string, v any) (string, bool) {
	fields, known := nativeSchemas[kind]
	if !known || nativePassThrough[kind] {
		return "", false
	}
	v = nativeInput(kind, v)
	var l nvIssues
	l.object(fields, []any{}, v)
	if l.unsure {
		return "", false
	}
	if refine := nativeRefine[kind]; refine != nil && !l.aborted() {
		if in, ok := v.(*jsjson.Object); ok && in != nil && !refine(in) {
			o := jsjson.NewObject()
			o.Set("code", "custom")
			o.Set("message", taskRefineMessage)
			o.Set("path", []any{"subagent_type"})
			l.list = append(l.list, nvIssue{o, true})
		}
	}
	if len(l.list) == 0 {
		return "", false
	}
	return renderIssues(l.list)
}

// renderIssues is getErrorMessage of a ZodError: JSON.stringify(issues, null, 2).
func renderIssues(list []nvIssue) (string, bool) {
	issues := make([]any, len(list))
	for i, x := range list {
		issues[i] = x.o
	}
	raw, err := jsjson.Marshal(issues)
	if err != nil {
		return "", false
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return "", false
	}
	return out.String(), true
}
