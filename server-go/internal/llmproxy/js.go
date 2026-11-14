package llmproxy

// js.go: the few JavaScript semantics the TypeScript converters lean on
// when they read an upstream's JSON (property reads that throw on
// null / undefined, `+` on mixed values, truthiness with undefined), so a
// malformed chunk fails with the message Node's would.

import (
	"crypto/rand"
	"fmt"
	"math"
	"strconv"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// undefinedT is JavaScript's undefined, which JSON values never hold. It
// must never reach jsonx.Marshal: setv drops it, as JSON.stringify does.
type undefinedT struct{}

var undefined any = undefinedT{}

func isUndef(v any) bool { _, ok := v.(undefinedT); return ok }

// nullish is `v == null`.
func nullish(v any) bool { return v == nil || isUndef(v) }

func truthy(v any) bool {
	if isUndef(v) {
		return false
	}
	return jsonx.Truthy(v)
}

func toStr(v any) string {
	if isUndef(v) {
		return "undefined"
	}
	return jsonx.ToString(v)
}

func toNum(v any) float64 {
	if isUndef(v) {
		return math.NaN()
	}
	return jsonx.ToNumber(v)
}

// jsAdd is `a + b` on JSON values (objects and arrays become strings).
func jsAdd(a, b any) any {
	if stringish(a) || stringish(b) {
		return toStr(a) + toStr(b)
	}
	return toNum(a) + toNum(b)
}

func stringish(v any) bool {
	switch v.(type) {
	case string, []any, *jsonx.Object:
		return true
	}
	return false
}

// jsErr is a thrown Error: its message is what the routes report.
type jsErr struct{ msg string }

func (e *jsErr) Error() string { return e.msg }

func newErr(msg string) error { return &jsErr{msg} }

// jsThrow carries a TypeError raised deep in a converter to recoverJS.
type jsThrow struct{ err error }

func throwType(format string, args ...any) {
	panic(jsThrow{&jsErr{fmt.Sprintf(format, args...)}})
}

// recoverJS turns a jsThrow into the function's error.
func recoverJS(err *error) {
	if p := recover(); p != nil {
		t, ok := p.(jsThrow)
		if !ok {
			panic(p)
		}
		*err = t.err
	}
}

func nullName(v any) string {
	if v == nil {
		return "null"
	}
	return "undefined"
}

// get is `v.k` (or `v[k]`).
func get(v any, k string) any {
	switch x := v.(type) {
	case nil, undefinedT:
		throwType("Cannot read properties of %s (reading '%s')", nullName(v), k)
	case *jsonx.Object:
		if x == nil {
			throwType("Cannot read properties of null (reading '%s')", k)
		}
		if e, ok := x.Get(k); ok {
			return e
		}
	case []any:
		if k == "length" {
			return float64(len(x))
		}
		if i, ok := arrayIndex(k); ok && i < len(x) {
			return x[i]
		}
	case string:
		u := utf16.Encode([]rune(x))
		if k == "length" {
			return float64(len(u))
		}
		if i, ok := arrayIndex(k); ok && i < len(u) {
			return string(utf16.Decode(u[i : i+1]))
		}
	}
	return undefined
}

// opt is `v?.k`.
func opt(v any, k string) any {
	if nullish(v) {
		return undefined
	}
	return get(v, k)
}

func arrayIndex(k string) (int, bool) {
	if k == "" || (len(k) > 1 && k[0] == '0') {
		return 0, false
	}
	n, err := strconv.Atoi(k)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// orDefault is `v ?? d`.
func orDefault(v, d any) any {
	if nullish(v) {
		return d
	}
	return v
}

// or is `v || d`.
func or(v, d any) any {
	if truthy(v) {
		return v
	}
	return d
}

// iterate is `for (const x of v)` (expr names v in the TypeError).
func iterate(v any, expr string) []any {
	switch x := v.(type) {
	case []any:
		return x
	case string:
		out := make([]any, 0, len(x))
		for _, r := range x {
			out = append(out, string(r))
		}
		return out
	}
	throwType("%s is not iterable", expr)
	return nil
}

// at is `v.at(-1)` on an array.
func last(a []any) any {
	if len(a) == 0 {
		return undefined
	}
	return a[len(a)-1]
}

// slice64 is `id.slice(0, 64)` (expr names id in the TypeError).
func slice64(v any, expr string) any {
	switch x := v.(type) {
	case string:
		u := utf16.Encode([]rune(x))
		if len(u) <= 64 {
			return x
		}
		return string(utf16.Decode(u[:64]))
	case []any:
		if len(x) <= 64 {
			return append([]any{}, x...)
		}
		return append([]any{}, x[:64]...)
	}
	throwType("%s.slice is not a function", expr)
	return nil
}

// hasIn is `k in v`.
func hasIn(v any, k string) bool {
	switch x := v.(type) {
	case *jsonx.Object:
		if x != nil {
			return x.Has(k)
		}
	case []any:
		return k == "length"
	}
	throwType("Cannot use 'in' operator to search for '%s' in %s", k, toStr(v))
	return false
}

// setv is `o[k] = v` as JSON.stringify later sees it: undefined is left out.
func setv(o *jsonx.Object, k string, v any) {
	if isUndef(v) {
		o.Delete(k)
		return
	}
	o.Set(k, v)
}

// obj builds an object from key, value pairs (undefined values left out).
func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		setv(o, kv[i].(string), kv[i+1])
	}
	return o
}

// randomUUID is crypto.randomUUID().
func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func uniqueID(prefix string) string { return prefix + "_" + randomUUID() }
